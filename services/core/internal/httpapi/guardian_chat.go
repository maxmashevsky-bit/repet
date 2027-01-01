package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"tutor-platform/services/core/internal/platform"
)

func (s *Server) guardianChatContacts(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	query := r.URL.Query()
	if query.Has("q") || query.Has("cursor") {
		for key, values := range query {
			if (key != "q" && key != "cursor") || len(values) != 1 {
				WriteError(w, ErrBadRequest)
				return
			}
		}
		term, cursor := strings.TrimSpace(query.Get("q")), query.Get("cursor")
		if utf8.RuneCountInString(term) > 120 || cursor != "" && !platform.ValidUUID(cursor) {
			WriteError(w, ErrBadRequest)
			return
		}
		page, err := s.store.SearchGuardianChatContacts(r.Context(), actor, term, cursor)
		catalogRespond(w, http.StatusOK, page, err)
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
