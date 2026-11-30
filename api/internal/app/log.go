package app

import (
	"context"
	"log/slog"
	"os"
)

type Logger interface {
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

// NewLogger writes JSON to stdout, which is what Cloud Run parses into structured
// log entries, and to otlp as well when it isn't nil: SetupOTel's Logs.
func NewLogger(otlp slog.Handler) Logger {
	stdout := slog.NewJSONHandler(os.Stdout, nil)
	if otlp == nil {
		return slog.New(stdout)
	}
	return slog.New(slog.NewMultiHandler(stdout, otlp))
}

// exportedLogKeys are the only attributes a log record takes to the OTLP endpoint. The
// rest (logins, emails, GitHub user IDs, paths with invite codes in them, confirmation
// links) stay in Cloud Run's logs. A list of what may leave, rather than of what may not,
// so a new log line with something personal in it stays home by default.
var exportedLogKeys = map[string]bool{
	"error":       true,
	"door":        true,
	"hint":        true,
	"cost":        true,
	"file":        true,
	"via":         true,
	"public":      true,
	"by_owner":    true,
	"count":       true,
	"status":      true,
	"method":      true,
	"duration_ms": true,
}

// unexportedLogMessages stay in Cloud Run's logs entirely. "request" is the access log:
// the spans already say all of it that may leave.
var unexportedLogMessages = map[string]bool{
	"request": true,
}

// allowListHandler passes on only exportedLogKeys.
type allowListHandler struct {
	next slog.Handler
}

func (h allowListHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h allowListHandler) Handle(ctx context.Context, r slog.Record) error {
	if unexportedLogMessages[r.Message] {
		return nil
	}
	kept := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if exportedLogKeys[a.Key] {
			kept.AddAttrs(a)
		}
		return true
	})
	return h.next.Handle(ctx, kept)
}

func (h allowListHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var kept []slog.Attr
	for _, a := range attrs {
		if exportedLogKeys[a.Key] {
			kept = append(kept, a)
		}
	}
	return allowListHandler{h.next.WithAttrs(kept)}
}

// WithGroup drops everything in the group: no key inside it is on the list.
func (h allowListHandler) WithGroup(string) slog.Handler {
	return allowListHandler{discard{}}
}

type discard struct{}

func (discard) Enabled(context.Context, slog.Level) bool  { return false }
func (discard) Handle(context.Context, slog.Record) error { return nil }
func (d discard) WithAttrs([]slog.Attr) slog.Handler      { return d }
func (d discard) WithGroup(string) slog.Handler           { return d }
