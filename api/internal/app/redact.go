package app

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// redactedAttributes never leave the API, whatever instrumentation sets them.
//
//   - client.address is the player's IP (otelhttp takes it from X-Forwarded-For), and
//     network.peer.address and network.peer.port are whoever connected: the privacy page
//     promises nobody is tracked by address.
//   - url.path carries secrets and people: invite codes in /join/{code}, logins in
//     /users/{login}. http.route says which endpoint it was, without them.
var redactedAttributes = map[attribute.Key]bool{
	"client.address":       true,
	"network.peer.address": true,
	"network.peer.port":    true,
	"url.path":             true,
}

// redactingExporter drops redactedAttributes from every span before it's exported.
// Redacting at the exporter, not where spans are made, covers instrumentation we
// don't control.
type redactingExporter struct {
	sdktrace.SpanExporter
}

func (e redactingExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	redacted := make([]sdktrace.ReadOnlySpan, len(spans))
	for i, s := range spans {
		redacted[i] = redactedSpan{s}
	}
	return e.SpanExporter.ExportSpans(ctx, redacted)
}

type redactedSpan struct {
	sdktrace.ReadOnlySpan
}

func (s redactedSpan) Attributes() []attribute.KeyValue {
	return redact(s.ReadOnlySpan.Attributes())
}

func redact(attrs []attribute.KeyValue) []attribute.KeyValue {
	kept := make([]attribute.KeyValue, 0, len(attrs))
	for _, a := range attrs {
		if !redactedAttributes[a.Key] {
			kept = append(kept, a)
		}
	}
	return kept
}
