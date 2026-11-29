package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"tutor-platform/services/core/internal/store"
)

func (s *Server) accountSessions(w http.ResponseWriter, r *http.Request) {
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
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	page, err := s.store.AccountSessions(r.Context(), actor, cookie.Value, offset)
	catalogRespond(w, http.StatusOK, page, err)
}

func (s *Server) revokeAccountSessions(w http.ResponseWriter, r *http.Request) {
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
	err = s.store.RevokeOtherAccountSessions(r.Context(), actor, cookie.Value, chi.URLParam(r, "sessionID"))
	catalogRespond(w, http.StatusOK, map[string]string{"status": "revoked"}, err)
}
