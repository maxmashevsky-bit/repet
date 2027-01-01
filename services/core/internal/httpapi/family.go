package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
)

func (s *Server) familyRoutes(r chi.Router) {
	r.Get("/api/v1/family/links", s.guardianLinks)
	r.Post("/api/v1/family/students/{studentID}/requests", s.requestGuardianInvitation)
	r.Post("/api/v1/family/links/{linkID}/confirm", s.confirmGuardianRequest)
	r.Post("/api/v1/family/invitations", s.createGuardianInvitation)
	r.Post("/api/v1/family/invitations/preview", s.guardianInvitation)
	r.Post("/api/v1/family/invitations/accept", s.guardianInvitation)
	r.Post("/api/v1/family/links/{linkID}/revoke", s.revokeGuardianLink)
	r.Get("/api/v1/family/children/{studentID}", s.familyReport)
	r.Post("/api/v1/family/children/{studentID}/read", s.familyRead)
	r.Post("/api/v1/family/notes", s.guardianNote)
	r.Get("/api/v1/family/students/{studentID}/notes", s.guardianNotes)
	r.Post("/api/v1/family/notes/{noteID}/withdraw", s.withdrawGuardianNote)
	r.Post("/api/v1/family/billing/reauthenticate", s.familyBillingReauthenticate())
	r.Group(func(billing chi.Router) {
		billing.Use(s.requireFamilyBillingSession)
		billing.Get("/api/v1/family/students/{studentID}/billing", s.familyBilling)
		billing.Patch("/api/v1/family/relations/{relationID}/billing", s.setBillingSettings)
		billing.Get("/api/v1/family/relations/{relationID}/payments", s.familyPaymentHistory)
		billing.Post("/api/v1/family/relations/{relationID}/payments", s.requestFamilyPayment)
		billing.Get("/api/v1/family/payments/pending", s.pendingFamilyPayments)
		billing.Get("/api/v1/family/refund-requests", s.listRefundRequests)
		billing.Post("/api/v1/family/payments/{paymentID}/refund-request", s.requestRefund)
		billing.Put("/api/v1/family/payments/{paymentID}/refund-resolution", s.resolveRefund)
		billing.Get("/api/v1/family/payments/{paymentID}/receipt", s.familyPaymentReceipt)
		billing.Patch("/api/v1/family/payments/{paymentID}", s.decideFamilyPayment)
	})
}
func (s *Server) guardianNotes(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	f, e := catalogFilter(r, "versions")
	if e != nil {
		WriteError(w, e)
		return
	}
	out, e := s.store.GuardianNotes(r.Context(), u, chi.URLParam(r, "studentID"), f)
	catalogRespond(w, 200, out, e)
}
func (s *Server) guardianLinks(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	f, e := catalogFilter(r, "versions")
	if e != nil {
		WriteError(w, e)
		return
	}
	out, e := s.store.GuardianLinks(r.Context(), u, f)
	catalogRespond(w, 200, out, e)
}
func (s *Server) createGuardianInvitation(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in domain.GuardianInviteInput
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	link, token, e := s.store.CreateGuardianInvitation(r.Context(), u, in)
	catalogRespond(w, 201, map[string]any{"link": link, "accept_url": "/family-invite#token=" + token}, e)
}
func (s *Server) requestGuardianInvitation(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in struct {
		GuardianEmail string `json:"guardian_email"`
	}
	if err = decodeJSON(r, &in); err != nil {
		WriteError(w, err)
		return
	}
	link, token, err := s.store.RequestGuardianInvitation(r.Context(), u, chi.URLParam(r, "studentID"), in.GuardianEmail)
	catalogRespond(w, 201, map[string]any{"link": link, "accept_url": "/family-invite#token=" + token}, err)
}

func (s *Server) confirmGuardianRequest(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var in struct {
		ConfirmShare bool `json:"confirm_share"`
	}
	if err = decodeJSON(r, &in); err != nil || !in.ConfirmShare {
		WriteError(w, apperr.ErrBadRequest)
		return
	}
	err = s.store.ConfirmGuardianRequest(r.Context(), u, chi.URLParam(r, "linkID"))
	catalogRespond(w, 200, map[string]string{"status": "confirmed"}, err)
}
func (s *Server) guardianInvitation(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	out, e := s.store.GuardianInvitation(r.Context(), u, in.Token, r.URL.Path == "/api/v1/family/invitations/accept")
	catalogRespond(w, 200, out, e)
}
func (s *Server) revokeGuardianLink(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in struct{}
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	e = s.family.Revoke(r.Context(), u, chi.URLParam(r, "linkID"))
	catalogRespond(w, 200, map[string]string{"status": "revoked"}, e)
}
func familyFilter(r *http.Request) (domain.FamilyFilter, error) {
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	f := domain.FamilyFilter{AnalyticsFilter: domain.AnalyticsFilter{From: today.AddDate(0, 0, -29), To: today.AddDate(0, 0, 30)}}
	for k, values := range r.URL.Query() {
		if len(values) != 1 {
			return f, apperr.ErrBadRequest
		}
		v := values[0]
		if k == "section" {
			if v == "" {
				return f, apperr.ErrBadRequest
			}
			f.Section = domain.FamilySection(v)
			continue
		}
		if k == "focus_id" {
			if v == "" {
				return f, apperr.ErrBadRequest
			}
			f.FocusID = v
			continue
		}
		if k == "from" || k == "to" {
			day, e := time.Parse("2006-01-02", v)
			if e != nil {
				return f, apperr.ErrBadRequest
			}
			if k == "from" {
				f.From = day
			} else {
				f.To = day
			}
			continue
		}
		n, e := strconv.Atoi(v)
		if e != nil {
			return f, apperr.ErrBadRequest
		}
		switch k {
		case "topic_offset":
			f.TopicOffset = n
		case "exam_offset":
			f.ExamOffset = n
		case "lesson_offset":
			f.LessonOffset = n
		case "assignment_offset":
			f.AssignmentOffset = n
		case "note_offset":
			f.NoteOffset = n
		case "event_offset":
			f.EventOffset = n
		case "result_offset":
			f.ResultOffset = n
		default:
			return f, apperr.ErrBadRequest
		}
	}
	return f, store.ValidateFamilyFilter(f)
}
func (s *Server) familyReport(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	f, e := familyFilter(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	out, e := s.store.FamilyReport(r.Context(), u, chi.URLParam(r, "studentID"), f)
	if e != nil || f.Section == "" {
		catalogRespond(w, 200, out, e)
		return
	}
	section := map[string]any{
		"student": out.Student, "from": out.From, "to": out.To,
		"generated_at": out.GeneratedAt, "unread": out.Unread,
	}
	switch f.Section {
	case domain.FamilyOverview:
		section["summary"], section["topics"], section["timeline"] = out.Summary, out.Topics, out.Timeline
	case domain.FamilyExams:
		section["exams"] = out.Exams
	case domain.FamilyLessons, domain.FamilyNextLesson:
		section["lessons"] = out.Lessons
	case domain.FamilyAssignments:
		section["assignments"] = out.Assignments
	case domain.FamilyNotes:
		section["notes"] = out.Notes
	case domain.FamilyEvents:
		section["events"] = out.Events
	case domain.FamilyResults:
		section["results"] = out.Results
	}
	catalogRespond(w, 200, section, nil)
}
func (s *Server) familyRead(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in struct{}
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	e = s.store.MarkFamilyRead(r.Context(), u, chi.URLParam(r, "studentID"))
	catalogRespond(w, 200, map[string]string{"status": "read"}, e)
}
func (s *Server) guardianNote(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in domain.GuardianNoteInput
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	out, e := s.store.CreateGuardianNote(r.Context(), u, in)
	catalogRespond(w, 201, out, e)
}
func (s *Server) withdrawGuardianNote(w http.ResponseWriter, r *http.Request) {
	u, e := s.currentUser(r)
	if e != nil {
		WriteError(w, e)
		return
	}
	var in struct{}
	if e = decodeJSON(r, &in); e != nil {
		WriteError(w, e)
		return
	}
	e = s.store.WithdrawGuardianNote(r.Context(), u, chi.URLParam(r, "noteID"))
	catalogRespond(w, 200, map[string]string{"status": "withdrawn"}, e)
}
