package httpapi

import (
	"errors"
	"net/http"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

func (s *Server) registerAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Password    string `json:"password"` // #nosec G117 -- This struct only decodes registration input.
		AcceptTerms bool   `json:"accept_terms"`
	}
	if err := decodeJSON(r, &req); err != nil || !req.AcceptTerms {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "register", req.Email)
	if !allowed {
		return
	}
	defer release()
	register := s.store.RegisterStudentWithConsent
	if s.cfg.RequireEmailVerification {
		register = s.store.RegisterStudentWithVerification
	}
	user, token, err := register(r.Context(), req.Email, req.DisplayName, req.Password, r.UserAgent(), r.RemoteAddr)
	if errors.Is(err, ErrConflict) {
		WriteJSON(w, http.StatusConflict, map[string]AppError{"error": {Code: "conflict", Message: "Не удалось создать аккаунт. Попробуйте войти или восстановить пароль."}})
		return
	}
	if err != nil {
		WriteError(w, err)
		return
	}
	s.setSessionCookie(w, token)
	s.setAuthFlags(&user)
	queued := s.cfg.RequireEmailVerification
	// The sent field remains an acceptance flag for existing clients.
	WriteJSON(w, http.StatusCreated, map[string]any{"user": user, "verification_email_sent": queued, "verification_email_queued": queued})
}

func (s *Server) loginAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"` // #nosec G117 -- This struct only decodes login input.
		MFACode  string `json:"mfa_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "login", req.Email)
	if !allowed {
		return
	}
	defer release()
	result, err := s.loginUser.Run(r.Context(), req.Email, req.Password, r.UserAgent(), r.RemoteAddr, req.MFACode, s.cfg.AuthMFAKey)
	if errors.Is(err, apperr.ErrMFARequired) {
		WriteJSON(w, http.StatusUnauthorized, map[string]AppError{"error": {Code: "mfa_required", Message: "Введите код из приложения-аутентификатора или резервный код."}})
		return
	}
	if err != nil {
		WriteError(w, err)
		return
	}
	if result.RetryAfter > 0 {
		s.writeRateLimited(w, "login", result.RetryAfter)
		return
	}
	s.setSessionCookie(w, result.Session)
	s.setAuthFlags(&result.User)
	WriteJSON(w, http.StatusOK, map[string]domain.User{"user": result.User})
}

func (s *Server) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	release, allowed := s.beginAuth(w, r, "forgot-password", req.Email)
	if !allowed {
		return
	}
	defer release()
	if err := s.store.QueuePasswordReset(r.Context(), req.Email); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "if_account_exists_email_will_be_sent"})
}
