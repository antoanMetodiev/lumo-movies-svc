// Package metrics pushes Go runtime memory/GC/goroutine metrics to Grafana
// Cloud via OTLP — the direct Go analog of the Java services'
// management.otlp.metrics.export.* setup, reusing the exact same
// GRAFANA_OTLP_ENDPOINT/GRAFANA_OTLP_AUTH env vars (endpoint already
// includes the full /v1/metrics path, same value as configured for the
// Java services) so this shows up in the same Grafana dashboard,
// service_name="lumo-movies-svc", for a direct side-by-side RAM comparison.
package metrics

import (
	"context"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Start wires up an OTLP/HTTP metrics exporter pushing every 60s (matching
// the Java services' management.otlp.metrics.export.step=60s), returning a
// shutdown func to call on graceful exit. A no-op (nil shutdown, nil error)
// when enabled is false — same as the Java side's export.enabled=false default.
func Start(ctx context.Context, enabled bool, endpointURL, authHeader string) (func(context.Context) error, error) {
	if !enabled || endpointURL == "" {
		return func(context.Context) error { return nil }, nil
	}

	exporter, err := otlpmetrichttp.New(ctx,
		otlpmetrichttp.WithEndpointURL(endpointURL),
		otlpmetrichttp.WithHeaders(map[string]string{"Authorization": authHeader}),
	)
	if err != nil {
		return nil, err
	}

	res, err := resource.Merge(resource.Default(),
		resource.NewWithAttributes(semconv.SchemaURL, semconv.ServiceName("lumo-movies-svc")))
	if err != nil {
		return nil, err
	}

	provider := metric.NewMeterProvider(
		metric.WithResource(res),
		metric.WithReader(metric.NewPeriodicReader(exporter, metric.WithInterval(60*time.Second))),
	)

	if err := runtime.Start(runtime.WithMeterProvider(provider), runtime.WithMinimumReadMemStatsInterval(15*time.Second)); err != nil {
		return nil, err
	}

	return provider.Shutdown, nil
}
