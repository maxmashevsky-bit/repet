package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

func (s *Server) mfaRoutes(r chi.Router) {
	r.Post("/api/v1/auth/mfa/enroll", s.enrollMFA)
	r.Post("/api/v1/auth/mfa/confirm", s.confirmMFA)
}

func (s *Server) setAuthFlags(user *domain.User) {
	user.EmailVerificationRequired = s.cfg.RequireEmailVerification
	user.MFAAvailable = user.Role.Privileged() && len(s.cfg.AuthMFAKey) == 32
	user.MFASetupRequired = s.cfg.RequirePrivilegedMFA && user.Role.Privileged() && !user.MFAEnabled
}

func (s *Server) mfaAllowed(w http.ResponseWriter, r *http.Request, user *domain.User) bool {
	s.setAuthFlags(user)
	if user.MFAEnabled && !user.SessionMFA {
		WriteError(w, ErrUnauthorized)
		return false
	}
	if !user.MFASetupRequired || r.Method == http.MethodGet && r.URL.Path == "/api/v1/me" {
		return true
	}
	if r.Method == http.MethodPost {
		switch r.URL.Path {
		case "/api/v1/auth/logout", "/api/v1/auth/verification-email", "/api/v1/auth/verify-email", "/api/v1/auth/mfa/enroll", "/api/v1/auth/mfa/confirm":
			return true
		}
	}
	WriteJSON(w, http.StatusForbidden, map[string]AppError{"error": {Code: "mfa_setup_required", Message: "Настройте двухфакторную аутентификацию, чтобы открыть кабинет."}})
	return false
}

func (s *Server) enrollMFA(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(sessionUserKey{}).(domain.User)
	cookie, err := r.Cookie(store.SessionCookieName)
	if !ok || err != nil {
		WriteError(w, ErrUnauthorized)
		return
	}
	var req struct {
		Password string `json:"password"` // #nosec G117 -- This field only decodes the password for an authenticated operation.
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "mfa-enroll", user.ID)
	if !allowed {
		return
	}
	defer release()
	secret, err := s.store.StartMFAEnrollment(r.Context(), user, cookie.Value, req.Password, s.cfg.AuthMFAKey)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"setup_key": secret})
}

func (s *Server) confirmMFA(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(sessionUserKey{}).(domain.User)
	cookie, err := r.Cookie(store.SessionCookieName)
	if !ok || err != nil {
		WriteError(w, ErrUnauthorized)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "mfa-confirm", user.ID)
	if !allowed {
		return
	}
	defer release()
	token, recoveryCodes, err := s.store.ConfirmMFAEnrollment(r.Context(), user, cookie.Value, req.Code, s.cfg.AuthMFAKey, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		WriteError(w, err)
		return
	}
	s.setSessionCookie(w, token)
	WriteJSON(w, http.StatusOK, map[string][]string{"recovery_codes": recoveryCodes})
}
