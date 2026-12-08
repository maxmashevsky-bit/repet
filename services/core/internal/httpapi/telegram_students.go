package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type telegramPlanCard struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RelationID string `json:"relation_id,omitempty"`
}

func telegramCard(card domain.PlanStudent) telegramPlanCard {
	return telegramPlanCard{ID: card.ID, Name: card.Name, RelationID: card.RelationID}
}

func (s *Server) telegramPlanCards(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	plan, err := s.store.GetTutorPlan(r.Context(), actor)
	if err != nil {
		WriteError(w, err)
		return
	}
	cards := make([]telegramPlanCard, 0, len(plan.Students))
	for _, card := range plan.Students {
		cards = append(cards, telegramCard(card))
	}
	WriteJSON(w, http.StatusOK, map[string][]telegramPlanCard{"students": cards})
}

func (s *Server) telegramStudents(w http.ResponseWriter, r *http.Request) {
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
	students, err := s.store.ListTutorRoster(r.Context(), actor, offset)
	catalogRespond(w, http.StatusOK, students, err)
}

func (s *Server) addTelegramPlanStudent(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input struct {
		RequestID string `json:"request_id"`
		Name      string `json:"name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	student, err := s.store.AddTutorPlanStudent(r.Context(), actor, input.RequestID, input.Name)
	catalogRespond(w, http.StatusCreated, telegramCard(student), err)
}

func (s *Server) createTelegramInvitation(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) == 0 {
		s.createInvitation(w, r)
		return
	}
	if len(keys) != 1 || !platform.ValidUUID(keys[0]) {
		WriteError(w, ErrBadRequest)
		return
	}
	s.createStudentInvitation(w, r, strings.ToLower(keys[0]))
}

func (s *Server) telegramInvitationToken(actor domain.User, requestID string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.TelegramBridgeSecret))
	mac.Write([]byte("telegram-student-invitation/v1:" + actor.OrganizationID + ":" + actor.ID + ":" + requestID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
