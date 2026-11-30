package telemetry

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const githubID = 9420018

type recorded struct {
	reader *sdkmetric.ManualReader
	spans  *tracetest.InMemoryExporter
	events *Events
	ctx    context.Context
	end    func()
}

func setup(t *testing.T, key string, unranked map[int64]bool) recorded {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	events, err := NewWithMeter(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test"), []byte(key), unranked)
	if err != nil {
		t.Fatal(err)
	}
	spans := tracetest.NewInMemoryExporter()
	ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)).Tracer("test").Start(context.Background(), "request")
	return recorded{reader: reader, spans: spans, events: events, ctx: ctx, end: func() { span.End() }}
}

// sums are each counter's data points, by metric name, as "attr=value,attr=value" → count.
func (r recorded) sums(t *testing.T) map[string]map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = map[string]int64{}
			for _, p := range m.Data.(metricdata.Sum[int64]).DataPoints {
				out[m.Name][p.Attributes.Encoded(attribute.DefaultEncoder())] += p.Value
			}
		}
	}
	return out
}

func (r recorded) spanAttrs(t *testing.T) map[attribute.Key]attribute.Value {
	t.Helper()
	r.end()
	spans := r.spans.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	out := map[attribute.Key]attribute.Value{}
	for _, a := range spans[0].Attributes {
		out[a.Key] = a.Value
	}
	return out
}

func TestVerifiedCountsTheRunAndEachFailedCheck(t *testing.T) {
	r := setup(t, "key", nil)
	r.events.Verified(r.ctx, 5, githubID, Failed, []FailedCheck{{ID: "service-up", Goal: 1, Kind: "http"}, {ID: "answers", Goal: 2, Kind: "job"}})

	sums := r.sums(t)
	if got := sums["aocn.door.verifies"]["aocn.door=5,aocn.outcome=failed,aocn.unranked=false"]; got != 1 {
		t.Errorf("verifies = %v", sums["aocn.door.verifies"])
	}
	failures := sums["aocn.door.check_failures"]
	for _, want := range []string{
		"aocn.check=service-up,aocn.check.kind=http,aocn.door=5,aocn.goal=1,aocn.outcome=failed,aocn.unranked=false",
		"aocn.check=answers,aocn.check.kind=job,aocn.door=5,aocn.goal=2,aocn.outcome=failed,aocn.unranked=false",
	} {
		if failures[want] != 1 {
			t.Errorf("check_failures has no %s: %v", want, failures)
		}
	}

	attrs := r.spanAttrs(t)
	if got := attrs["aocn.outcome"].AsString(); got != Failed {
		t.Errorf("span outcome = %q", got)
	}
	if got := attrs["aocn.failed_checks"].AsStringSlice(); len(got) != 2 {
		t.Errorf("span failed checks = %v", got)
	}
}

// The player goes on the span, where countDistinct finds them, and never on a metric, where
// every player would be a series of their own.
func TestThePlayerIsOnTheSpanOnly(t *testing.T) {
	r := setup(t, "key", nil)
	r.events.DoorOpened(r.ctx, 1, githubID, false)

	for name, points := range r.sums(t) {
		for attrs := range points {
			if strings.Contains(attrs, "aocn.player") {
				t.Errorf("%s carries the player: %s", name, attrs)
			}
		}
	}
	attrs := r.spanAttrs(t)
	if got, want := attrs["aocn.player"].AsString(), r.events.Player(githubID).Value.AsString(); got != want {
		t.Errorf("span player = %q, want %q", got, want)
	}
	if !attrs["aocn.signed_in"].AsBool() {
		t.Error("a signed-in open isn't marked signed in")
	}
}

func TestAnAnonymousOpenIsCountedWithoutAPlayer(t *testing.T) {
	r := setup(t, "key", nil)
	r.events.DoorOpened(r.ctx, 1, 0, false)

	if got := r.sums(t)["aocn.door.opens"]["aocn.door=1,aocn.preview=false,aocn.signed_in=false,aocn.unranked=false"]; got != 1 {
		t.Errorf("anonymous open not counted: %v", r.sums(t))
	}
	if _, ok := r.spanAttrs(t)["aocn.player"]; ok {
		t.Error("an anonymous open has a player")
	}
}

func TestUnrankedPlayersAreTagged(t *testing.T) {
	r := setup(t, "key", map[int64]bool{githubID: true})
	r.events.HintOpened(r.ctx, 3, 1, githubID)

	if got := r.sums(t)["aocn.hints.opened"]["aocn.door=3,aocn.hint=1,aocn.unranked=true"]; got != 1 {
		t.Errorf("hint by an unranked player: %v", r.sums(t))
	}
}

// The same player is the same aocn.player every time, so they can be counted once; another
// key gives another value, so the value alone can't be traced back by hashing every ID.
func TestPlayerIsAStableKeyedHash(t *testing.T) {
	a, _ := NewWithMeter(sdkmetric.NewMeterProvider().Meter("test"), []byte("one key"), nil)
	b, _ := NewWithMeter(sdkmetric.NewMeterProvider().Meter("test"), []byte("another key"), nil)

	first, again := a.Player(githubID).Value.AsString(), a.Player(githubID).Value.AsString()
	if first != again {
		t.Errorf("same player, same key: %q then %q", first, again)
	}
	if other := a.Player(githubID + 1).Value.AsString(); other == first {
		t.Error("two players got the same value")
	}
	if b.Player(githubID).Value.AsString() == first {
		t.Error("another key gave the same value")
	}
	if strings.Contains(first, "9420018") || len(first) != 16 {
		t.Errorf("player = %q, want 16 hex digits that don't contain the ID", first)
	}
}

func TestNilEventsRecordNothing(t *testing.T) {
	var e *Events
	ctx := context.Background()
	e.DoorOpened(ctx, 1, githubID, false)
	e.Verified(ctx, 1, githubID, Passed, nil)
	e.HintOpened(ctx, 1, 1, githubID)
	e.LoggedIn(ctx, "cli", githubID)
	e.Leaderboard(ctx, "joined", githubID)
	e.Subscription(ctx, "confirmed")
}
