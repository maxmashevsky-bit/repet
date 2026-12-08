package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

func TestTracingPostsOTLP(t *testing.T) {
	received := make(chan bool, 1)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		select {
		case received <- err == nil && len(body) > 0 && r.Method == http.MethodPost &&
			r.URL.Path == "/v1/traces" && r.Header.Get("Content-Type") == "application/x-protobuf":
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	provider, err := startTracing(ctx, collector.URL, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Shutdown(ctx)
	// Use a trace ID inside the configured 5% sample to exercise the exporter deterministically.
	parent := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1}})
	_, span := provider.Tracer("test").Start(trace.ContextWithSpanContext(ctx, parent), "synthetic")
	span.End()
	if err := provider.ForceFlush(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-received:
		if !ok {
			t.Fatal("received an invalid OTLP request")
		}
	case <-ctx.Done():
		t.Fatal("the exporter did not reach the collector")
	}
}
