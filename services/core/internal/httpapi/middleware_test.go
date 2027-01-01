package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestRequestLogDoesNotExposePathToken(t *testing.T) {
	var output bytes.Buffer
	router := chi.NewRouter()
	router.Use(requestLog(slog.New(slog.NewTextHandler(&output, nil)), func(string, string, int, time.Duration) {}, nil))
	router.Post("/invitations/{token}/accept", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/invitations/private-invitation-code/accept", nil))
	if strings.Contains(output.String(), "private-invitation-code") || !strings.Contains(output.String(), "/invitations/{token}/accept") {
		t.Fatalf("request log must contain only the route pattern: %s", output.String())
	}
}

func TestRequestDiagnosticsExcludeClientData(t *testing.T) {
	var output bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&output, nil))
	var telemetry apiTelemetry
	spans := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()), sdktrace.WithSpanProcessor(spans))
	router := chi.NewRouter()
	router.Use(requestID, requestLog(log, telemetry.observeHTTP, provider.Tracer("test")), recoverRequest(log))
	router.Get("/readyz", func(http.ResponseWriter, *http.Request) {})
	router.Get("/api/v1/resources/{id}", func(_ http.ResponseWriter, r *http.Request) {
		if middleware.GetReqID(r.Context()) == "" {
			t.Error("missing server-generated request ID")
		}
		panic("private-panic-value")
	})
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/readyz", nil))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/resources/private-route-id?token=private-query-value", nil)
	req.Header.Set("X-Request-ID", "private-request-header")
	req.Header.Set("Traceparent", "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb-01")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", w.Code)
	}
	telemetry.write(&output)
	diagnostics := output.String()
	if strings.Contains(diagnostics, "private-") {
		t.Fatal("request details appeared in diagnostics")
	}
	captured := spans.Ended()
	if len(captured) != 1 || captured[0].Name() != "GET /api/v1/resources/{id}" ||
		captured[0].SpanContext().TraceID().String() == "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected recorded spans: %d", len(captured))
	}
	for _, expected := range []string{
		`"msg":"http_panic"`,
		`repet_http_requests_total{status_class="5xx"} 1`,
		`repet_http_request_duration_seconds_count 1`,
		`repet_http_route_duration_seconds_count{method="GET",route="/api/v1/resources/{id}"} 1`,
	} {
		if !strings.Contains(diagnostics, expected) {
			t.Errorf("missing %q", expected)
		}
	}
}

func TestBrowserWriteOrigin(t *testing.T) {
	handler := protectBrowserWrites([]string{"https://repet.example"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		name, method, fetchSite string
		origins                 []string
		want                    int
	}{
		{"permitted origin", http.MethodPatch, "same-origin", []string{"https://repet.example"}, 204},
		{"foreign origin", http.MethodPost, "cross-site", []string{"https://another.example"}, 403},
		{"opaque origin", http.MethodDelete, "cross-site", []string{"null"}, 403},
		{"repeated origin", http.MethodPut, "", []string{"https://repet.example", "https://repet.example"}, 403},
		{"same site foreign origin", http.MethodPost, "same-site", nil, 403},
		{"cross site without origin", http.MethodPost, "cross-site", nil, 403},
		{"read", http.MethodGet, "cross-site", nil, 204},
		{"machine client", http.MethodPost, "", nil, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/v1/profile", nil)
			req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			for _, origin := range tc.origins {
				req.Header.Add("Origin", origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestRequestLogDistinguishesCanceledRequest(t *testing.T) {
	for _, cancelEarly := range []bool{false, true} {
		var output bytes.Buffer
		router := chi.NewRouter()
		router.Use(requestLog(slog.New(slog.NewTextHandler(&output, nil)), func(string, string, int, time.Duration) {}, nil))
		router.Get("/api/v1/test", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
		ctx, cancel := context.WithCancel(t.Context())
		if cancelEarly {
			cancel()
		}
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/test", nil))
		cancel()
		if strings.Contains(output.String(), "request_canceled=true") != cancelEarly || !strings.Contains(output.String(), "status=500") {
			t.Fatalf("unexpected diagnostics: %s", output.String())
		}
	}
}
