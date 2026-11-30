// Package telemetry records what players do (open a door, verify it, open a hint, sign in,
// join a leaderboard, sign up for door emails) as OTel metrics, and as attributes on the
// request's span.
//
// The counters answer "how many"; the span attributes answer "how many different players",
// with countDistinct over aocn.player in DQL. A player is never named: aocn.player is a keyed
// hash of their GitHub user ID, the same for every request of theirs, and useless to anyone
// without the key.
package telemetry

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const scope = "github.com/katharinasick/aocn/api/internal/telemetry"

// Outcomes of an aocn verify.
const (
	Passed   = "passed"
	Failed   = "failed"
	NotReady = "not_ready"
)

// Events records them. A nil *Events records nothing, for tests and handlers that don't
// care.
type Events struct {
	key      []byte
	unranked map[int64]bool

	opens         metric.Int64Counter
	verifies      metric.Int64Counter
	checkFailures metric.Int64Counter
	hints         metric.Int64Counter
	logins        metric.Int64Counter
	leaderboards  metric.Int64Counter
	subscriptions metric.Int64Counter
}

// New records with the global meter provider. Players are hashed with an HMAC keyed from
// key, so the same key gives the same aocn.player across restarts; another key starts
// everyone over. unranked are the GitHub user IDs tagged aocn.unranked, so playtests can be
// left out of the numbers.
func New(key []byte, unranked map[int64]bool) (*Events, error) {
	return NewWithMeter(otel.Meter(scope), key, unranked)
}

// NewWithMeter is New with its own meter, for tests.
func NewWithMeter(meter metric.Meter, key []byte, unranked map[int64]bool) (*Events, error) {
	e := &Events{key: key, unranked: unranked}
	var err error
	counters := []struct {
		into        *metric.Int64Counter
		name, about string
	}{
		{&e.opens, "aocn.door.opens", "Door bundles downloaded with aocn open"},
		{&e.verifies, "aocn.door.verifies", "aocn verify runs, by outcome"},
		{&e.checkFailures, "aocn.door.check_failures", "Checks that failed in an aocn verify run, by check"},
		{&e.hints, "aocn.hints.opened", "Hints opened with aocn hint"},
		{&e.logins, "aocn.logins", "Sign-ins, on the website or from the CLI"},
		{&e.leaderboards, "aocn.leaderboards", "Leaderboards created and joined"},
		{&e.subscriptions, "aocn.subscriptions", "Door email signups, requested and confirmed"},
	}
	for _, c := range counters {
		if *c.into, err = meter.Int64Counter(c.name, metric.WithDescription(c.about)); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// Player is the attribute that stands for a GitHub user ID: the first 16 hex digits of its
// HMAC-SHA256. A plain hash would be no use, since GitHub user IDs are few enough to try
// them all.
func (e *Events) Player(githubUserID int64) attribute.KeyValue {
	mac := hmac.New(sha256.New, e.key)
	mac.Write([]byte(strconv.FormatInt(githubUserID, 10)))
	return attribute.String("aocn.player", hex.EncodeToString(mac.Sum(nil))[:16])
}

// DoorOpened is an aocn open that got the bundle. githubUserID is 0 for a player who isn't
// signed in, who is counted but not told apart.
func (e *Events) DoorOpened(ctx context.Context, door int, githubUserID int64, preview bool) {
	if e == nil {
		return
	}
	attrs := []attribute.KeyValue{attribute.Int("aocn.door", door), attribute.Bool("aocn.signed_in", githubUserID != 0), attribute.Bool("aocn.preview", preview)}
	e.record(ctx, e.opens, githubUserID, attrs)
}

// FailedCheck is a check that failed in an aocn verify.
type FailedCheck struct {
	// ID is the check's hash, from checks.yaml.
	ID string
	// Goal is the mission line it belongs to, from 1, or 0 for none, like a ready check.
	Goal int
	// Kind is "ready", "http", "job" or "login".
	Kind string
}

// Verified is an aocn verify that was saved, with the checks that failed in it.
func (e *Events) Verified(ctx context.Context, door int, githubUserID int64, outcome string, failedChecks []FailedCheck) {
	if e == nil {
		return
	}
	attrs := []attribute.KeyValue{attribute.Int("aocn.door", door), attribute.String("aocn.outcome", outcome)}
	e.record(ctx, e.verifies, githubUserID, attrs)
	ids := make([]string, len(failedChecks))
	for i, check := range failedChecks {
		ids[i] = check.ID
		e.checkFailures.Add(ctx, 1, metric.WithAttributes(
			attribute.Int("aocn.door", door),
			attribute.String("aocn.outcome", outcome),
			attribute.String("aocn.check", check.ID),
			attribute.Int("aocn.goal", check.Goal),
			attribute.String("aocn.check.kind", check.Kind),
			e.unrankedAttr(githubUserID),
		))
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.StringSlice("aocn.failed_checks", ids))
}

// HintOpened is a hint opened for the first time; opening it again isn't one.
func (e *Events) HintOpened(ctx context.Context, door, hint int, githubUserID int64) {
	if e == nil {
		return
	}
	e.record(ctx, e.hints, githubUserID, []attribute.KeyValue{attribute.Int("aocn.door", door), attribute.Int("aocn.hint", hint)})
}

// LoggedIn is a sign-in, via "website" or "cli".
func (e *Events) LoggedIn(ctx context.Context, via string, githubUserID int64) {
	if e == nil {
		return
	}
	e.record(ctx, e.logins, githubUserID, []attribute.KeyValue{attribute.String("aocn.via", via)})
}

// Leaderboard is a leaderboard "created" or "joined".
func (e *Events) Leaderboard(ctx context.Context, action string, githubUserID int64) {
	if e == nil {
		return
	}
	e.record(ctx, e.leaderboards, githubUserID, []attribute.KeyValue{attribute.String("aocn.action", action)})
}

// Subscription is a door email signup "requested" or "confirmed". Nobody is signed in, so
// it's only counted.
func (e *Events) Subscription(ctx context.Context, step string) {
	if e == nil {
		return
	}
	e.record(ctx, e.subscriptions, 0, []attribute.KeyValue{attribute.String("aocn.step", step)})
}

// record counts the event and puts it on the request's span, with the player there only:
// one value per player on a metric would be a series per player.
func (e *Events) record(ctx context.Context, counter metric.Int64Counter, githubUserID int64, attrs []attribute.KeyValue) {
	attrs = append(attrs, e.unrankedAttr(githubUserID))
	counter.Add(ctx, 1, metric.WithAttributes(attrs...))
	if githubUserID != 0 {
		attrs = append(attrs, e.Player(githubUserID))
	}
	trace.SpanFromContext(ctx).SetAttributes(attrs...)
}

func (e *Events) unrankedAttr(githubUserID int64) attribute.KeyValue {
	return attribute.Bool("aocn.unranked", e.unranked[githubUserID])
}
