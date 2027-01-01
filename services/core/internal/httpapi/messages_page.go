package httpapi

import (
	"net/http"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) messagesPage(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var query domain.MessagesPageQuery
	for key, values := range r.URL.Query() {
		if len(values) != 1 {
			WriteError(w, ErrBadRequest)
			return
		}
		value := values[0]
		switch key {
		case "q":
			query.Search = value
		case "kind":
			query.Kind = value
		case "conversation":
			query.ConversationID = value
		case "history":
			if value != "1" {
				WriteError(w, ErrBadRequest)
				return
			}
			query.IncludeHistory = true
		case "cursor":
			date, id, valid := strings.Cut(value, "/")
			activity, err := time.Parse(time.RFC3339Nano, date)
			if !valid || err != nil {
				WriteError(w, ErrBadRequest)
				return
			}
			query.After = &domain.ConversationCursor{Activity: activity, ID: id}
		default:
			WriteError(w, ErrBadRequest)
			return
		}
	}
	view, err := s.messagesView.Read(r.Context(), actor, query)
	catalogRespond(w, http.StatusOK, view, err)
}
