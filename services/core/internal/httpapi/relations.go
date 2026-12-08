package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) endRelation(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	if err = s.store.EndRelation(r.Context(), actor, chi.URLParam(r, "relationID")); err != nil {
		WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
