package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) telegramBridgeRoutes(r chi.Router) {
	if s.cfg.TelegramBridgeSecret == "" || s.cfg.TelegramBridgeChatID <= 0 || s.cfg.TutorApplicationOwnerEmail == "" {
		return
	}
	r.Route("/api/v1/telegram", func(api chi.Router) {
		api.Use(s.authenticateTelegramBridge)
		api.Use(s.limitAuthenticated)
		api.Get("/planner", s.tutorPlan)
		api.Put("/planner", s.tutorPlan)
		api.Get("/applications", s.telegramApplications)
		api.Patch("/applications/{applicationID}", s.telegramApplicationStatus)
		api.Get("/relations/{relationID}/billing", s.telegramBilling)
		api.Get("/payments/pending", s.pendingFamilyPayments)
		api.Get("/payments/{paymentID}/receipt", s.familyPaymentReceipt(true))
		api.Patch("/payments/{paymentID}", s.decideFamilyPayment)
		api.Get("/calendar/lessons", s.calendarLessons)
		api.Get("/lessons/{lessonID}/workflow", s.lessonWorkflow)
		api.Patch("/lessons/{lessonID}/workflow", s.lessonWorkflow)
		api.Get("/reminders", s.telegramLessonReminders)
	})
}

// The trusted bot backend supplies the sender's private chat after authenticating its Telegram update.
func (s *Server) authenticateTelegramBridge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credentials := r.Header.Values("Authorization")
		if len(credentials) != 1 || subtle.ConstantTimeCompare([]byte(credentials[0]), []byte("Bearer "+s.cfg.TelegramBridgeSecret)) != 1 {
			WriteError(w, ErrUnauthorized)
			return
		}
		chats := r.Header.Values("X-Telegram-Private-Chat-Id")
		if len(chats) != 1 || chats[0] != strconv.FormatInt(s.cfg.TelegramBridgeChatID, 10) || r.Header.Get("Origin") != "" {
			WriteError(w, ErrForbidden)
			return
		}
		actor, err := s.store.TelegramBridgeTutor(r.Context(), s.cfg.TutorApplicationOwnerEmail)
		if err != nil {
			WriteError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionUserKey{}, actor)))
	})
}

func (s *Server) telegramBilling(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	account, err := s.store.TutorFamilyBillingAccount(r.Context(), actor, chi.URLParam(r, "relationID"))
	catalogRespond(w, http.StatusOK, account, err)
}

func (s *Server) telegramLessonReminders(w http.ResponseWriter, r *http.Request) {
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
	reminders, err := s.store.TutorLessonReminders(r.Context(), actor, time.Now(), offset)
	catalogRespond(w, http.StatusOK, reminders, err)
}

type telegramApplication struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Goal    string `json:"goal"`
	Grade   string `json:"grade"`
	Status  string `json:"status"`
}

func applicationForTelegram(a domain.TutorApplication) telegramApplication {
	return telegramApplication{ID: a.ID, Name: a.Name, Contact: a.Contact, Goal: a.Goal, Grade: a.Grade, Status: a.Status}
}

func (s *Server) telegramApplications(w http.ResponseWriter, r *http.Request) {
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
	page, err := s.store.ListTutorApplications(r.Context(), actor, offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	items := make([]telegramApplication, len(page.Applications))
	for i, a := range page.Applications {
		items[i] = applicationForTelegram(a)
	}
	WriteJSON(w, http.StatusOK, struct {
		Applications []telegramApplication `json:"applications"`
		NewCount     int                   `json:"new_count"`
		NextOffset   *int                  `json:"next_offset"`
	}{items, page.NewCount, page.NextOffset})
}

func (s *Server) telegramApplicationStatus(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, err)
		return
	}
	updated, err := s.store.UpdateTutorApplicationStatus(r.Context(), actor, chi.URLParam(r, "applicationID"), req.Status)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, applicationForTelegram(updated))
}
