package httpapi

import (
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

var telegramContact = regexp.MustCompile(`^@[a-zA-Z][a-zA-Z0-9_]{4,31}$`)
var phoneSeparators = strings.NewReplacer(" ", "", "\u00a0", "", "-", "", "(", "", ")", "")

type tutorApplication struct {
	domain.TutorApplicationFields
	Consent bool `json:"consent"`
}

func (s *Server) sendTutorApplication(w http.ResponseWriter, r *http.Request) {
	if !slices.Contains(s.cfg.CORSAllowedOrigins, r.Header.Get("Origin")) {
		WriteError(w, ErrForbidden)
		return
	}
	if s.cfg.TutorApplicationOwnerEmail == "" && s.cfg.TutorApplicationEmail == "" {
		writeApplicationUnavailable(w)
		return
	}
	ip := r.RemoteAddr
	if ip == "" {
		ip = "unknown"
	}
	s.acceptTutorApplication(w, r, "tutor-application:ip", ip, false)
}

func (s *Server) submitTelegramApplication(w http.ResponseWriter, r *http.Request) {
	if !s.hasTelegramBridgeCredential(r) {
		WriteError(w, ErrUnauthorized)
		return
	}
	chatID, ok := telegramPrivateChatID(r)
	if !ok || len(r.Header.Values("Origin")) != 0 {
		WriteError(w, ErrForbidden)
		return
	}
	s.acceptTutorApplication(w, r, "tutor-application:telegram-chat", strconv.FormatInt(chatID, 10), true)
}

func (s *Server) acceptTutorApplication(w http.ResponseWriter, r *http.Request, scope, subject string, requireKey bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var application tutorApplication
	if err := decodeJSON(r, &application); err != nil || !application.normalize() {
		WriteError(w, ErrBadRequest)
		return
	}
	key := ""
	if headers := r.Header.Values("Idempotency-Key"); requireKey || len(headers) != 0 {
		if len(headers) != 1 || !platform.ValidUUID(headers[0]) {
			WriteError(w, ErrBadRequest)
			return
		}
		key = headers[0]
	}
	retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), []store.AuthLimit{
		{Scope: scope, Subject: subject, Maximum: 5, Window: 15 * time.Minute},
		{Scope: "tutor-application:global", Subject: "server", Maximum: 30, Window: time.Hour},
	})
	if err != nil {
		WriteError(w, err)
		return
	}
	if retry > 0 {
		if key != "" && s.cfg.TutorApplicationOwnerEmail != "" {
			matched, err := s.store.MatchTutorApplicationSubmission(r.Context(), s.cfg.TutorApplicationOwnerEmail, application.TutorApplicationFields, key)
			if err != nil {
				WriteError(w, err)
				return
			}
			if matched {
				writeApplicationAccepted(w)
				return
			}
		}
		s.writeRateLimited(w, "tutor-application", retry)
		return
	}
	if s.cfg.TutorApplicationOwnerEmail != "" {
		waitForTelegramChat := s.cfg.TutorApplicationTelegramPairingCode != ""
		if err := s.store.CreateTutorApplication(r.Context(), s.cfg.TutorApplicationOwnerEmail, application.TutorApplicationFields, key, s.cfg.TutorApplicationTelegramChatID, waitForTelegramChat); err != nil {
			WriteError(w, err)
			return
		}
	} else {
		err := sendEmail(r.Context(), s.cfg, s.cfg.TutorApplicationEmail, "Репет: новая заявка на занятия", application.emailBody())
		s.telemetry.observeEmail(err)
		if err != nil {
			s.log.Warn("tutor application email delivery failed")
			writeApplicationUnavailable(w)
			return
		}
	}
	writeApplicationAccepted(w)
}

func writeApplicationAccepted(w http.ResponseWriter) {
	WriteJSON(w, http.StatusCreated, map[string]string{"status": "sent"})
}

func (s *Server) listTutorApplications(w http.ResponseWriter, r *http.Request) {
	user, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	page, err := s.store.ListTutorApplications(r.Context(), user, offset)
	if err != nil {
		WriteError(w, err)
		return
	}
	configuredOwner := user.OrganizationID == store.DefaultOrganizationID && strings.EqualFold(user.Email, s.cfg.TutorApplicationOwnerEmail)
	WriteJSON(w, http.StatusOK, struct {
		domain.TutorApplicationPage
		Enabled bool `json:"enabled"`
	}{page, configuredOwner || len(page.Applications) > 0 || offset > 0})
}

func (s *Server) updateTutorApplicationStatus(w http.ResponseWriter, r *http.Request) {
	if !slices.Contains(s.cfg.CORSAllowedOrigins, r.Header.Get("Origin")) {
		WriteError(w, ErrForbidden)
		return
	}
	user, err := s.currentUser(r)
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
	item, err := s.store.UpdateTutorApplicationStatus(r.Context(), user, chi.URLParam(r, "applicationID"), req.Status)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, item)
}

func writeApplicationUnavailable(w http.ResponseWriter) {
	WriteJSON(w, http.StatusServiceUnavailable, map[string]AppError{
		"error": {Code: "application_unavailable", Message: "Пока не удалось отправить заявку.", Status: http.StatusServiceUnavailable},
	})
}

func (a *tutorApplication) normalize() bool {
	a.Name = strings.TrimSpace(a.Name)
	a.Contact = strings.TrimSpace(a.Contact)
	a.Grade = strings.TrimSpace(a.Grade)
	a.Note = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(a.Note, "\r\n", "\n"), "\r", "\n"))
	return a.Consent && a.Name != "" && validApplicationText(a.Name, 80, false) &&
		validApplicationText(a.Contact, 120, false) && validApplicationContact(a.Contact) &&
		domain.TutorApplicationGoalLabel(a.Goal) != "" && validApplicationText(a.Grade, 40, false) &&
		validApplicationText(a.Note, 500, true)
}

func validApplicationText(value string, maximum int, multiline bool) bool {
	return utf8.RuneCountInString(value) <= maximum && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t'))
	}) < 0
}

func validApplicationContact(value string) bool {
	if strings.HasPrefix(value, "@") {
		return telegramContact.MatchString(value)
	}
	if strings.Contains(value, "@") {
		address, err := mail.ParseAddress(value)
		return err == nil && address.Address == value
	}
	phone := strings.TrimPrefix(phoneSeparators.Replace(value), "+")
	return len(phone) >= 7 && len(phone) <= 15 && strings.IndexFunc(phone, func(r rune) bool {
		return r < '0' || r > '9'
	}) < 0
}

func (a tutorApplication) emailBody() string {
	return fmt.Sprintf("Имя: %s\nКонтакт для ответа: %s\nЦель: %s\n", a.Name, a.Contact, domain.TutorApplicationGoalLabel(a.Goal))
}
