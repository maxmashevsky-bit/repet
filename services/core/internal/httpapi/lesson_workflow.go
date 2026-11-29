package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) lessonWorkflow(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	lessonID := chi.URLParam(r, "lessonID")
	var out domain.LessonWorkflow
	if r.Method == http.MethodGet {
		out, err = s.store.GetLessonWorkflow(r.Context(), actor, lessonID)
	} else {
		var input domain.LessonWorkflowInput
		if err = decodeJSON(r, &input); err == nil {
			out, err = s.store.ChangeLessonWorkflow(r.Context(), actor, lessonID, input)
		}
	}
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, out)
}
