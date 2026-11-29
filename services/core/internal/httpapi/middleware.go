package httpapi

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"tutor-platform/services/core/internal/auth"
)

func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		next.ServeHTTP(w, r)
	})
}

func CORS(allowed []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && slices.Contains(allowed, origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Idempotency-Key,X-Dev-User-ID,X-Dev-Email,X-Dev-Role,X-Dev-Display-Name")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func protectBrowserWrites(allowed []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			origins := r.Header.Values("Origin")
			if len(origins) != 0 {
				if len(origins) != 1 || !slices.Contains(allowed, origins[0]) {
					WriteError(w, ErrForbidden)
					return
				}
			} else if metadata := r.Header.Get("Sec-Fetch-Site"); metadata == "cross-site" || metadata == "same-site" {
				WriteError(w, ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func Authenticate(provider auth.IdentityProvider, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := provider.Authenticate(r)
			if err != nil {
				log.Info("authentication failed", "request_id", middleware.GetReqID(r.Context()))
				WriteError(w, ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
}

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), middleware.RequestIDKey, rand.Text())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func recoverRequest(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					if recovered == http.ErrAbortHandler {
						panic(recovered)
					}
					log.Error("http_panic", "request_id", middleware.GetReqID(r.Context()))
					WriteError(w, ErrInternal)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func requestLog(log *slog.Logger, observe func(string, string, int, time.Duration), tracer trace.Tracer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			apiRequest := strings.HasPrefix(r.URL.Path, "/api/v1/")
			var span trace.Span
			if apiRequest && tracer != nil {
				ctx, active := tracer.Start(r.Context(), "HTTP", trace.WithSpanKind(trace.SpanKindServer))
				span = active
				defer span.End()
				r = r.WithContext(ctx)
			}
			next.ServeHTTP(ww, r)
			elapsed := time.Since(start)
			path := chi.RouteContext(r.Context()).RoutePattern()
			if path == "" {
				path = "[unmatched]"
			}
			method := r.Method
			switch method {
			case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				method = "[other]"
			}
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			if apiRequest {
				observe(method, path, status, elapsed)
			}
			attrs := []any{
				"request_id", middleware.GetReqID(r.Context()),
				"method", method,
				"path", path,
				"status", status,
				"duration_ms", elapsed.Milliseconds(),
			}
			if span != nil && span.IsRecording() {
				span.SetName(method + " " + path)
				span.SetAttributes(attribute.String("http.request.method", method),
					attribute.String("http.route", path), attribute.Int("http.response.status_code", status))
				if status >= 500 {
					span.SetStatus(codes.Error, "")
				}
				attrs = append(attrs, "trace_id", span.SpanContext().TraceID().String())
			}
			log.Info("http_request", attrs...)
		})
	}
}
