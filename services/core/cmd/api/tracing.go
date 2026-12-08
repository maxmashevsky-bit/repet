package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func startTracing(ctx context.Context, endpoint string, log *slog.Logger) (*sdktrace.TracerProvider, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("invalid OTLP endpoint")
	}
	if parsed.Path == "" {
		parsed.Path = "/v1/traces"
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(parsed.String()),
		otlptracehttp.WithHTTPClient(client), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}))
	if err != nil {
		return nil, errors.New("could not initialize OTLP exporter")
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { log.Warn("OTLP trace export failed") }))
	return sdktrace.NewTracerProvider(
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "repet-api"))),
		sdktrace.WithSampler(sdktrace.TraceIDRatioBased(0.05)),
		sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(1024),
			sdktrace.WithMaxExportBatchSize(256), sdktrace.WithExportTimeout(4*time.Second)),
	), nil
}
