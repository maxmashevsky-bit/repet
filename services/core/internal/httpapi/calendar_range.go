package httpapi

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"tutor-platform/services/core/internal/store"
)

// Register inside the authenticated API group in the main server.
func (s *Server) calendarRoutes(r chi.Router) {
	r.Get("/api/v1/calendar/lessons", s.calendarLessons)
	r.Get("/api/v1/lessons/{lessonID}/workflow", s.lessonWorkflow)
	r.Patch("/api/v1/lessons/{lessonID}/workflow", s.lessonWorkflow)
}

func calendarRangeQuery(r *http.Request) (time.Time, time.Time, int, error) {
	query := r.URL.Query()
	// No client-provided actor, organization, role or resource selector is accepted.
	for key, values := range query {
		if (key != "from" && key != "to" && key != "offset") || len(values) != 1 {
			return time.Time{}, time.Time{}, 0, ErrBadRequest
		}
	}
	from, err := time.Parse(time.RFC3339, query.Get("from"))
	if err != nil {
		return time.Time{}, time.Time{}, 0, ErrBadRequest
	}
	to, err := time.Parse(time.RFC3339, query.Get("to"))
	if err != nil {
		return time.Time{}, time.Time{}, 0, ErrBadRequest
	}
	offset, err := pageOffset(r)
	if err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	return from, to, offset, store.ValidateCalendarRange(from, to, offset)
}

func (s *Server) calendarLessons(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	from, to, offset, err := calendarRangeQuery(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	page, err := s.store.ListCalendarLessons(r.Context(), actor, from, to, offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, page)
}
