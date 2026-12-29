package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/identity"
	"tutor-platform/services/core/internal/store"
)

func NewBotInternalServer(cfg config.Config, log *slog.Logger, st *store.Store) chi.Router {
	return newBotInternalServer(cfg, log, st, st)
}

func newBotInternalServer(cfg config.Config, log *slog.Logger, st *store.Store, limits authRequestLimiter) chi.Router {
	s := &Server{cfg: cfg, log: log, store: st, authLimits: limits, inviteStudent: identity.NewStudentInvitation(st)}
	r := chi.NewRouter()
	r.Use(requestID)
	r.Use(requestLog(log, s.telemetry.observeHTTP, nil))
	r.Use(recoverRequest(log))
	r.Use(SecurityHeaders)
	r.Use(middleware.SetHeader("Cache-Control", "private, no-store"))
	r.Use(serviceRequestsOnly)
	r.Use(middleware.Timeout(15 * time.Second))
	r.Use(middleware.AllowContentType("application/json"))
	s.telegramBridgeRoutes(r)
	s.learningTelegramInternalRoutes(r)
	s.learningVKInternalRoutes(r)
	return r
}

func serviceRequestsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Origin")) > 0 || len(r.Header.Values("Cookie")) > 0 || len(r.Header.Values("Sec-Fetch-Site")) > 0 {
			WriteError(w, ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
