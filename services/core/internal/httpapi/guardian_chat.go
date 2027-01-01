package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) guardianChatContacts(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.GuardianChatContacts(r.Context(), actor)
	catalogRespond(w, http.StatusOK, map[string]any{"contacts": items}, err)
}

func (s *Server) startGuardianChat(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	id, err := s.store.StartGuardianChat(r.Context(), actor, chi.URLParam(r, "grantID"))
	catalogRespond(w, http.StatusOK, map[string]string{"id": id}, err)
}
