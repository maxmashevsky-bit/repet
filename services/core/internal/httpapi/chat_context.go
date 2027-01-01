package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"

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

func (s *Server) searchChat(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input struct {
		Text   string `json:"text"`
		Before int64  `json:"before_sequence"`
	}
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	conversationID := chi.URLParam(r, "conversationID")
	if !platform.ValidUUID(conversationID) {
		WriteError(w, ErrBadRequest)
		return
	}
	if s.cfg.AuthRateLimitsEnabled {
		retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), []store.AuthLimit{
			{Scope: "product:chat-search", Subject: actor.OrganizationID + ":" + actor.ID, Maximum: 30, Window: time.Minute},
			{Scope: "product:chat-search-thread", Subject: actor.ID + ":" + conversationID, Maximum: 15, Window: time.Minute},
		})
		if err != nil {
			WriteError(w, err)
			return
		}
		if retry > 0 {
			s.writeRateLimited(w, "chat-search", retry)
			return
		}
	}
	result, err := s.store.SearchChat(r.Context(), actor, conversationID, input.Text, input.Before)
	catalogRespond(w, http.StatusOK, result, err)
}

func (s *Server) setChatMuted(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input struct {
		Muted *bool `json:"muted"`
	}
	if err := decodeJSON(r, &input); err != nil || input.Muted == nil {
		WriteError(w, ErrBadRequest)
		return
	}
	if err := s.store.SetChatMuted(r.Context(), actor, chi.URLParam(r, "conversationID"), *input.Muted); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, input)
}
