package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A real request through otelhttp, so a new otelhttp version that names the IP or the
// path differently fails here instead of sending it to the backend.
func TestExportedSpansCarryNoAddressOrPath(t *testing.T) {
	recorder := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(redactingExporter{recorder}))
	defer provider.Shutdown(context.Background())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /join/{code}", func(w http.ResponseWriter, r *http.Request) {})
	handler := otelhttp.NewHandler(mux, "", otelhttp.WithTracerProvider(provider))

	req := httptest.NewRequest(http.MethodGet, "/join/secret-invite-code", nil)
	req.RemoteAddr = "203.0.113.7:51234"
	req.Header.Set("X-Forwarded-For", "198.51.100.23, 203.0.113.7")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	spans := recorder.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	for _, a := range spans[0].Attributes {
		value := a.Value.Emit()
		for _, leak := range []string{"198.51.100.23", "203.0.113.7", "secret-invite-code"} {
			if strings.Contains(value, leak) {
				t.Errorf("%s = %q leaks %q", a.Key, value, leak)
			}
		}
	}
}
