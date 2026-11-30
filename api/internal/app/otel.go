package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const defaultServiceName = "aocn-api"

// OTel is what SetupOTel installed.
type OTel struct {
	// Shutdown flushes buffered spans, metrics and logs. The caller must invoke it before
	// exiting or whatever was recorded since the last export is lost.
	Shutdown func(context.Context) error
	// Logs sends log records to the OTLP endpoint, nil without one. Pass it to NewLogger.
	Logs slog.Handler
}

// SetupOTel installs global tracer and meter providers.
//
// Everything is configured through the standard OTEL_* environment variables, so no
// backend is named in code: infra/ sets OTEL_EXPORTER_OTLP_ENDPOINT to the Dynatrace
// tenant and OTEL_EXPORTER_OTLP_HEADERS to the header carrying its token. With no
// endpoint configured, spans go to stdout and metrics and logs nowhere, which keeps
// local development and tests independent of any collector.
func SetupOTel(ctx context.Context, log Logger) (OTel, error) {
	// The SDK reads service.name from OTEL_SERVICE_NAME. Defaulting the variable
	// rather than the resource keeps the environment authoritative, so a deployment
	// can override it without a code change.
	if os.Getenv("OTEL_SERVICE_NAME") == "" {
		if err := os.Setenv("OTEL_SERVICE_NAME", defaultServiceName); err != nil {
			return OTel{}, fmt.Errorf("defaulting OTEL_SERVICE_NAME: %w", err)
		}
	}

	res, err := resource.New(ctx, resource.WithFromEnv(), resource.WithTelemetrySDK())
	if err != nil {
		return OTel{}, fmt.Errorf("building otel resource: %w", err)
	}

	// W3C trace context, so a trace started by the website or the CLI continues here
	// rather than beginning again.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		exporter, err := stdouttrace.New()
		if err != nil {
			return OTel{}, fmt.Errorf("creating stdout trace exporter: %w", err)
		}
		// Unbatched, so a span shows up the moment it ends. Only used locally.
		traces := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter), sdktrace.WithResource(res))
		otel.SetTracerProvider(traces)
		log.Info("No OTLP endpoint configured, tracing to stdout, no metrics or logs")
		return OTel{Shutdown: traces.Shutdown}, nil
	}

	traceExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return OTel{}, fmt.Errorf("creating otlp trace exporter: %w", err)
	}
	// Batched, because exporting per span would put a network call in the request path.
	// Redacted, because this one leaves the API.
	traces := sdktrace.NewTracerProvider(sdktrace.WithBatcher(redactingExporter{traceExporter}), sdktrace.WithResource(res))
	otel.SetTracerProvider(traces)

	// Delta, because Dynatrace refuses cumulative sums. It also suits Cloud Run: an instance
	// that scales away takes no running total with it.
	metricExporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithTemporalitySelector(
		func(sdkmetric.InstrumentKind) metricdata.Temporality { return metricdata.DeltaTemporality },
	))
	if err != nil {
		return OTel{}, fmt.Errorf("creating otlp metric exporter: %w", err)
	}
	metrics := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter)), sdkmetric.WithResource(res))
	otel.SetMeterProvider(metrics)

	logExporter, err := otlploghttp.New(ctx)
	if err != nil {
		return OTel{}, fmt.Errorf("creating otlp log exporter: %w", err)
	}
	logs := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)), sdklog.WithResource(res))
	global.SetLoggerProvider(logs)

	log.Info("Sending traces, metrics and logs to the OTLP endpoint")
	return OTel{
		Shutdown: func(ctx context.Context) error {
			return errors.Join(traces.Shutdown(ctx), metrics.Shutdown(ctx), logs.Shutdown(ctx))
		},
		Logs: allowListHandler{otelslog.NewHandler("github.com/katharinasick/aocn/api", otelslog.WithLoggerProvider(logs))},
	}, nil
}
