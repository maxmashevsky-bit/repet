package httpapi

import (
	"errors"
	"net/http"
	"time"

	"tutor-platform/services/core/internal/store"
)

func (s *Server) familyBillingReauthenticate() http.HandlerFunc {
	work := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request) {
		actor, err := s.currentUser(r)
		if err != nil {
			WriteError(w, err)
			return
		}
		cookie, err := r.Cookie(store.SessionCookieName)
		if err != nil {
			WriteError(w, ErrUnauthorized)
			return
		}
		var input struct {
			Password string `json:"password"` // #nosec G117 -- User-provided password is only verified against its stored hash.
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if err := decodeJSON(r, &input); err != nil || len(input.Password) == 0 || len(input.Password) > 72 {
			WriteError(w, ErrBadRequest)
			return
		}
		select {
		case work <- struct{}{}:
			defer func() { <-work }()
		default:
			s.writeRateLimited(w, "billing_reauthentication", time.Second)
			return
		}
		retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), []store.AuthLimit{
			{Scope: "billing:reauth:account", Subject: actor.ID, Maximum: 5, Window: 5 * time.Minute},
			{Scope: "billing:reauth:global", Subject: "server", Maximum: 100, Window: time.Minute},
		})
		if err != nil {
			WriteError(w, err)
			return
		}
		if retry > 0 {
			s.writeRateLimited(w, "billing_reauthentication", retry)
			return
		}
		err = s.store.ConfirmFamilyBillingSession(r.Context(), actor, cookie.Value, input.Password)
		if errors.Is(err, store.ErrInvalidBillingPassword) {
			WriteJSON(w, http.StatusForbidden, map[string]AppError{"error": {Code: "billing_password_invalid", Message: "password verification failed"}})
			return
		}
		if err != nil {
			WriteError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) requireFamilyBillingSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, err := s.currentUser(r)
		if err != nil {
			WriteError(w, err)
			return
		}
		cookie, err := r.Cookie(store.SessionCookieName)
		if err != nil {
			WriteError(w, ErrUnauthorized)
			return
		}
		confirmed, err := s.store.FamilyBillingSessionConfirmed(r.Context(), actor, cookie.Value)
		if err != nil {
			WriteError(w, err)
			return
		}
		if !confirmed {
			WriteJSON(w, http.StatusForbidden, map[string]AppError{"error": {Code: "billing_reauthentication_required", Message: "confirm your password to access billing"}})
			return
		}
		next.ServeHTTP(w, r)
	})
}
