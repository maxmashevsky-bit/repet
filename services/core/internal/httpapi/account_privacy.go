package httpapi

import (
	"net/http"
	"time"

	"tutor-platform/services/core/internal/store"
)

func (s *Server) exportAccountProfile(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var session string
	if cookie, err := r.Cookie(store.SessionCookieName); err == nil {
		session = cookie.Value
	}
	out, err := s.store.AccountDataExport(r.Context(), actor, session)
	if err != nil {
		WriteError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="repet-profile.json"`)
	WriteJSON(w, http.StatusOK, out)
}

func (s *Server) accountDeletionRequest(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if err := decodeJSON(r, &input); err != nil || !input.Confirm {
			WriteError(w, ErrBadRequest)
			return
		}
		if err := s.store.RequestAccountDeletion(r.Context(), actor); err != nil {
			WriteError(w, err)
			return
		}
	}
	requested, err := s.store.AccountDeletionRequestedAt(r.Context(), actor)
	catalogRespond(w, http.StatusOK, map[string]*time.Time{"requested_at": requested}, err)
}
