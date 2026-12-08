package httpapi

import (
	"net/http"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

func (s *Server) acceptTutorInvitation(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(sessionUserKey{}).(domain.User)
	cookie, err := r.Cookie(store.SessionCookieName)
	if !ok || err != nil {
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
	updated, rotated, err := s.store.AcceptTutorInvite(r.Context(), user, req.Token, cookie.Value, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		WriteError(w, err)
		return
	}
	if rotated != "" {
		s.setSessionCookie(w, rotated)
	}
	s.setAuthFlags(&updated)
	WriteJSON(w, http.StatusOK, map[string]domain.User{"user": updated})
}
