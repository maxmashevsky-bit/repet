package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
)

type applicationTestLimit struct {
	retry time.Duration
	calls int
}

func (*applicationTestLimit) ConsumeAuthLimit(context.Context, string, string, int, time.Duration) (time.Duration, error) {
	panic("expected a single transaction for both application limits")
}

func (l *applicationTestLimit) ConsumeAuthLimits(_ context.Context, limits []store.AuthLimit) (time.Duration, error) {
	l.calls++
	if len(limits) != 2 || limits[0].Scope != "tutor-application:ip" || limits[1].Scope != "tutor-application:global" {
		panic("missing application rate limits")
	}
	return l.retry, nil
}

func TestTutorApplicationDelivery(t *testing.T) {
	const origin = "http://localhost:3000"
	const valid = `{"name":"Мария","contact":"+7 (999) 123-45-67","goal":"oge","grade":"9","note":"Пробела в геометрии", "consent":true}`
	addr, messages := testSMTP(t)
	cfg := config.Config{
		CORSAllowedOrigins: []string{origin}, RequestBodyLimitByte: 1 << 20,
		SMTPAddr: addr, SMTPFrom: "no-reply@example.test", TutorApplicationEmail: "tutor@example.test",
	}
	limits := &applicationTestLimit{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := newServer(cfg, logger, nil, nil, limits)
	post := func(handler http.Handler, requestOrigin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tutor-applications", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", requestOrigin)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	for _, tc := range []struct {
		name, origin, body string
		status             int
	}{
		{"missing origin", "", valid, http.StatusForbidden},
		{"foreign origin", "http://elsewhere.test", valid, http.StatusForbidden},
		{"missing consent", origin, strings.Replace(valid, "true", "false", 1), http.StatusBadRequest},
		{"invalid contact", origin, strings.Replace(valid, "+7 (999) 123-45-67", "некорректный контакт", 1), http.StatusBadRequest},
		{"server-owned field", origin, strings.TrimSuffix(valid, "}") + `,"owner_id":"other"}`, http.StatusBadRequest},
		{"oversized request", origin, strings.Repeat(" ", 8<<10) + valid, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := post(handler, tc.origin, tc.body).Code; got != tc.status {
				t.Fatalf("status %d, expected %d", got, tc.status)
			}
		})
	}
	if limits.calls != 0 {
		t.Fatalf("invalid applications used the delivery quota: %d", limits.calls)
	}
	limits.retry = 15 * time.Second
	if got := post(handler, origin, valid); got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "15" {
		t.Fatalf("unexpected rate limit response: %d %s", got.Code, got.Body)
	}
	limits.retry = 0
	if got := post(handler, origin, valid); got.Code != http.StatusCreated || !strings.Contains(got.Body.String(), `"status":"sent"`) {
		t.Fatalf("unexpected submission response: %d %s", got.Code, got.Body)
	}
	select {
	case message := <-messages:
		for _, part := range []string{"To: tutor@example.test", "Имя: Мария", "Контакт: +7 (999) 123-45-67", "Цель: Подготовка к ОГЭ", "Пробела в геометрии"} {
			if !strings.Contains(message, part) {
				t.Fatalf("SMTP message is missing %q", part)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("SMTP did not receive the application")
	}
	select {
	case <-messages:
		t.Fatal("an invalid or limited application reached SMTP")
	default:
	}
	for _, unavailable := range []config.Config{{CORSAllowedOrigins: []string{origin}}, {
		CORSAllowedOrigins: []string{origin}, RequestBodyLimitByte: 1 << 20,
		SMTPFrom: cfg.SMTPFrom, TutorApplicationEmail: cfg.TutorApplicationEmail,
	}} {
		if got := post(newServer(unavailable, logger, nil, nil, limits), origin, valid).Code; got != http.StatusServiceUnavailable {
			t.Fatalf("expected unavailable mail to return 503, got %d", got)
		}
	}
}
