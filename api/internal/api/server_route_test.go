package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// The exporter drops url.path, so http.route is what tells endpoints apart: it must be the
// pattern, never the path with the player's invite code in it.
func TestSpansCarryTheRoute(t *testing.T) {
	recorder := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(recorder))
	defer provider.Shutdown(context.Background())

	mux := http.NewServeMux()
	mux.HandleFunc("POST /join/{code}", func(w http.ResponseWriter, r *http.Request) {})
	handler := otelhttp.NewHandler(withRoute(mux), "", otelhttp.WithTracerProvider(provider), otelhttp.WithSpanNameFormatter(spanName))

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/join/abc123", nil))

	spans := recorder.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	if got := spans[0].Name; got != "POST /join/{code}" {
		t.Errorf("span name = %q, want the pattern", got)
	}
	var route string
	for _, a := range spans[0].Attributes {
		if a.Key == "http.route" {
			route = a.Value.AsString()
		}
	}
	if route != "/join/{code}" {
		t.Errorf("http.route = %q, want /join/{code}", route)
	}
}
