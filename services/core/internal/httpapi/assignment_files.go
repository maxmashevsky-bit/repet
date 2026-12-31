package httpapi

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

func homeworkUpload(r *http.Request) bool {
	path := r.URL.Path
	return r.Method == http.MethodPost &&
		(strings.HasPrefix(path, "/api/v1/homework-templates/") && strings.Count(path, "/") == 4 ||
			strings.HasPrefix(path, "/api/v1/assignments/") && strings.HasSuffix(path, "/file-homework/draft"))
}

func assignmentUploadPayloadLimit(r *http.Request) int64 {
	if homeworkUpload(r) || r.Method == http.MethodPost &&
		strings.HasPrefix(r.URL.Path, "/api/v1/assignments/") && strings.HasSuffix(r.URL.Path, "/file-homework/report") {
		return 2 << 20
	}
	if assignmentUpload(r) {
		return 64 << 10
	}
	return 0
}

func assignmentUpload(r *http.Request) bool {
	path := r.URL.Path
	return homeworkUpload(r) || r.Method == http.MethodPost && (path == "/api/v1/assignments" ||
		strings.HasPrefix(path, "/api/v1/assignments/") && strings.HasSuffix(path, "/submit"))
}

func multipartAssignment(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "multipart/form-data" && assignmentUpload(r)
}

func (s *Server) limitAssignmentUpload(w http.ResponseWriter, r *http.Request, actor domain.User) bool {
	if !multipartAssignment(r) {
		return true
	}
	retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), []store.AuthLimit{
		{Scope: "product:assignment-upload:user", Subject: actor.OrganizationID + ":" + actor.ID, Maximum: 10, Window: time.Minute},
		{Scope: "product:assignment-upload:organization", Subject: actor.OrganizationID, Maximum: 120, Window: time.Minute},
	})
	if err != nil {
		WriteError(w, err)
		return false
	}
	if retry > 0 {
		s.writeRateLimited(w, "assignment-upload", retry)
		return false
	}
	return true
}

func decodeAssignmentRequest(r *http.Request, target any) ([]store.AssignmentFileInput, error) {
	if !multipartAssignment(r) {
		return nil, decodeJSON(r, target)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, ErrBadRequest
	}
	var files []store.AssignmentFileInput
	var payload []byte
	remaining := int64(store.AssignmentFilesMaxBytes)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrBadRequest
		}
		switch part.FormName() {
		case "payload":
			limit := assignmentUploadPayloadLimit(r)
			if payload != nil || part.FileName() != "" {
				return nil, ErrBadRequest
			}
			payload, err = io.ReadAll(io.LimitReader(part, limit+1))
			if err != nil || int64(len(payload)) > limit {
				return nil, ErrBadRequest
			}
		case "files":
			if len(files) >= store.AssignmentFilesMaxCount || part.FileName() == "" {
				return nil, ErrBadRequest
			}
			data, err := io.ReadAll(io.LimitReader(part, remaining+1))
			if err != nil || len(data) == 0 || int64(len(data)) > remaining {
				return nil, ErrBadRequest
			}
			remaining -= int64(len(data))
			files = append(files, store.AssignmentFileInput{Filename: part.FileName(), Data: data})
		default:
			return nil, ErrBadRequest
		}
	}
	if len(payload) == 0 {
		return nil, ErrBadRequest
	}
	jsonRequest := r.Clone(r.Context())
	jsonRequest.Body = io.NopCloser(bytes.NewReader(payload))
	return files, decodeJSON(jsonRequest, target)
}

func (s *Server) downloadAssignmentFile(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	file, data, err := s.store.DownloadAssignmentFile(r.Context(), actor, chi.URLParam(r, "assignmentID"), chi.URLParam(r, "fileID"))
	if err != nil {
		WriteError(w, err)
		return
	}
	writeAssignmentFile(w, file, data, false)
}

func writeAssignmentFile(w http.ResponseWriter, file domain.AssignmentFile, data []byte, inline bool) {
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": file.Filename}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data) // #nosec G705 -- The response serves validated content with nosniff and a sandbox CSP.
}
