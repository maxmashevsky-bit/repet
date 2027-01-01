package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (s *Server) chatContext(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var before int64
	if value := r.URL.Query().Get("before_sequence"); value != "" {
		before, err = strconv.ParseInt(value, 10, 64)
		if err != nil || before <= 0 {
			WriteError(w, ErrBadRequest)
			return
		}
	}
	context, err := s.store.ChatContext(r.Context(), actor, chi.URLParam(r, "conversationID"), before)
	catalogRespond(w, http.StatusOK, context, err)
}
