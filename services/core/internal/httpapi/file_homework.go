package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) fileHomeworkRoutes(r chi.Router) {
	r.Get("/api/v1/homework-templates", s.listHomeworkTemplates)
	r.Get("/api/v1/homework-templates/{templateID}", s.getHomeworkTemplate)
	r.Post("/api/v1/homework-templates/{templateID}", s.saveHomeworkTemplate)
	r.Post("/api/v1/homework-templates/{templateID}/copy", s.copyHomeworkTemplate)
	r.Post("/api/v1/homework-templates/{templateID}/issue", s.issueHomework)
	r.Get("/api/v1/homework-templates/{templateID}/files/{fileID}", s.homeworkTemplateFile)
	r.Get("/api/v1/assignments/{assignmentID}/file-homework", s.getFileHomework)
	r.Post("/api/v1/assignments/{assignmentID}/file-homework/draft", s.saveHomeworkDraft)
	r.Post("/api/v1/assignments/{assignmentID}/file-homework/submit", s.submitFileHomework)
	r.Post("/api/v1/assignments/{assignmentID}/file-homework/report", s.saveHomeworkReport)
	r.Get("/api/v1/assignments/{assignmentID}/file-homework/files/{fileID}", s.fileHomeworkFile)
}

func (s *Server) listHomeworkTemplates(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	items, err := s.store.ListHomeworkTemplates(r.Context(), actor, r.URL.Query().Get("q"), offset)
	more := len(items) > 20
	if more {
		items = items[:20]
	}
	catalogRespond(w, http.StatusOK, map[string]any{"templates": items, "has_more": more}, err)
}

func (s *Server) getHomeworkTemplate(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	revision := 0
	if raw := r.URL.Query().Get("revision"); raw != "" {
		revision, err = strconv.Atoi(raw)
		if err != nil {
			WriteError(w, ErrBadRequest)
			return
		}
	}
	out, err := s.store.GetHomeworkTemplate(r.Context(), actor, chi.URLParam(r, "templateID"), revision)
	catalogRespond(w, http.StatusOK, out, err)
}

func (s *Server) saveHomeworkTemplate(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in domain.HomeworkTemplateInput
	files, err := decodeAssignmentRequest(r, &in)
	if err != nil {
		WriteError(w, err)
		return
	}
	out, err := s.store.SaveHomeworkTemplate(r.Context(), actor, chi.URLParam(r, "templateID"), in, files)
	catalogRespond(w, http.StatusOK, out, err)
}

func (s *Server) copyHomeworkTemplate(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	out, err := s.store.CopyHomeworkTemplate(r.Context(), actor, chi.URLParam(r, "templateID"))
	catalogRespond(w, http.StatusCreated, out, err)
}

func (s *Server) issueHomework(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in domain.HomeworkIssueInput
	if err := decodeJSON(r, &in); err != nil {
		WriteError(w, err)
		return
	}
	ids, err := s.store.IssueHomework(r.Context(), actor, chi.URLParam(r, "templateID"), in)
	catalogRespond(w, http.StatusCreated, map[string]any{"assignment_ids": ids}, err)
}

func (s *Server) getFileHomework(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	out, err := s.store.GetFileHomework(r.Context(), actor, chi.URLParam(r, "assignmentID"))
	catalogRespond(w, http.StatusOK, out, err)
}

func (s *Server) saveHomeworkDraft(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in domain.HomeworkDraftInput
	files, err := decodeAssignmentRequest(r, &in)
	if err != nil {
		WriteError(w, err)
		return
	}
	revision, draft, err := s.store.SaveHomeworkDraft(r.Context(), actor, chi.URLParam(r, "assignmentID"), in, files)
	catalogRespond(w, http.StatusOK, map[string]any{"revision": revision, "draft": draft}, err)
}

func (s *Server) submitFileHomework(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in domain.HomeworkSubmitInput
	if err := decodeJSON(r, &in); err != nil {
		WriteError(w, err)
		return
	}
	id := chi.URLParam(r, "assignmentID")
	if err = s.store.SubmitFileHomework(r.Context(), actor, id, in); err != nil {
		WriteError(w, err)
		return
	}
	out, err := s.store.GetFileHomework(r.Context(), actor, id)
	catalogRespond(w, http.StatusOK, out, err)
}

func (s *Server) saveHomeworkReport(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in domain.HomeworkReportInput
	if err := decodeJSON(r, &in); err != nil {
		WriteError(w, err)
		return
	}
	id := chi.URLParam(r, "assignmentID")
	if err = s.store.SaveHomeworkReport(r.Context(), actor, id, in); err != nil {
		WriteError(w, err)
		return
	}
	out, err := s.store.GetFileHomework(r.Context(), actor, id)
	catalogRespond(w, http.StatusOK, out, err)
}

func (s *Server) homeworkTemplateFile(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	file, data, err := s.store.DownloadHomeworkTemplateFile(r.Context(), actor, chi.URLParam(r, "templateID"), chi.URLParam(r, "fileID"))
	if err != nil {
		WriteError(w, err)
		return
	}
	s.writeHomeworkFile(w, r, file, data)
}

func (s *Server) fileHomeworkFile(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	file, data, err := s.store.DownloadFileHomework(r.Context(), actor, chi.URLParam(r, "assignmentID"), chi.URLParam(r, "fileID"))
	if err != nil {
		WriteError(w, err)
		return
	}
	s.writeHomeworkFile(w, r, file, data)
}

func (s *Server) writeHomeworkFile(w http.ResponseWriter, r *http.Request, file domain.AssignmentFile, data []byte) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		writeAssignmentFile(w, file, data, false)
		return
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 || page > 100 || file.ContentType != "application/pdf" {
		WriteError(w, ErrBadRequest)
		return
	}
	image, pages, err := s.store.RenderHomeworkPDF(r.Context(), data, page)
	if err != nil {
		WriteError(w, err)
		return
	}
	w.Header().Set("X-PDF-Pages", strconv.Itoa(pages))
	writeAssignmentFile(w, domain.AssignmentFile{Filename: "page.png", ContentType: "image/png"}, image, true)
}
