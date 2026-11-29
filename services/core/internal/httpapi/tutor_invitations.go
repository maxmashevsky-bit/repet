package httpapi

import (
	"net/http"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) acceptTutorInvitation(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(sessionUserKey{}).(domain.User)
	if !ok {
		WriteError(w, ErrUnauthorized)
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, ErrBadRequest)
		return
	}
	updated, err := s.store.AcceptTutorInvite(r.Context(), user, req.Token)
	if err != nil {
		WriteError(w, err)
		return
	}
	updated.EmailVerificationRequired = s.cfg.RequireEmailVerification
	WriteJSON(w, http.StatusOK, map[string]domain.User{"user": updated})
}
