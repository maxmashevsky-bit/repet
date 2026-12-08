package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
	"tutor-platform/services/core/internal/vk"
)

type learningNotificationHandler struct {
	server     *Server
	accounts   store.LearningNotificationAccounts
	channel    string
	label      string
	enabled    bool
	linkSecret string
	startURL   func(code string) string
}

func (s *Server) learningTelegramHandler() learningNotificationHandler {
	cfg := s.cfg.LearningTelegram
	return learningNotificationHandler{
		server:     s,
		accounts:   s.store.LearningTelegramAccounts(),
		channel:    "telegram",
		label:      "Telegram",
		enabled:    cfg.Enabled(),
		linkSecret: cfg.LinkSecret,
		startURL: func(code string) string {
			return "https://t.me/" + cfg.Username + "?start=" + code
		},
	}
}

func (s *Server) learningVKHandler() learningNotificationHandler {
	cfg := s.cfg.LearningVK
	return learningNotificationHandler{
		server:     s,
		accounts:   s.store.LearningVKAccounts(),
		channel:    "vk",
		label:      "ВК",
		enabled:    cfg.Enabled(),
		linkSecret: cfg.LinkSecret,
		startURL: func(code string) string {
			query := url.Values{"ref": {code}, "ref_source": {vk.LearningLinkRefSource}}
			return "https://vk.me/club" + strconv.FormatInt(cfg.GroupID, 10) + "?" + query.Encode()
		},
	}
}

func (s *Server) learningTelegramRoutes(api chi.Router) {
	s.learningTelegramHandler().registerSettings(api, "/api/v1/me/telegram")
}

func (s *Server) learningVKRoutes(api chi.Router) {
	s.learningVKHandler().registerSettings(api, "/api/v1/me/vk")
}

func (s *Server) learningTelegramInternalRoutes(router chi.Router) {
	router.Post(telegram.LearningLinkEndpoint, s.learningTelegramHandler().reserveLink)
}

func (s *Server) learningVKInternalRoutes(router chi.Router) {
	router.Post(vk.LearningLinkEndpoint, s.learningVKHandler().reserveLink)
}

func (h learningNotificationHandler) registerSettings(api chi.Router, base string) {
	api.Get(base, h.settings)
	api.Delete(base, h.settings)
	api.Post(base+"/link", h.createLink)
	api.Post(base+"/link/{requestID}/confirm", h.changeLink)
	api.Delete(base+"/link/{requestID}", h.changeLink)
	api.Put(base+"/preferences", h.setPreferences)
}

func (h learningNotificationHandler) actor(w http.ResponseWriter, r *http.Request) (domain.User, bool) {
	if (r.Method == http.MethodPost || r.Method == http.MethodPut) && !h.enabled {
		WriteError(w, ErrNotFound)
		return domain.User{}, false
	}
	actor, err := h.server.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return domain.User{}, false
	}
	return actor, true
}

func (h learningNotificationHandler) settings(w http.ResponseWriter, r *http.Request) {
	actor, allowed := h.actor(w, r)
	if !allowed {
		return
	}
	var state store.LearningNotificationState
	var err error
	if r.Method == http.MethodDelete {
		state, err = h.accounts.Disconnect(r.Context(), actor)
	} else {
		state, err = h.accounts.State(r.Context(), actor)
	}
	h.writeState(w, state, err)
}

func (h learningNotificationHandler) createLink(w http.ResponseWriter, r *http.Request) {
	actor, allowed := h.actor(w, r)
	if !allowed || !h.canLink(w, actor) {
		return
	}
	retry, err := h.server.store.ConsumeAuthLimit(r.Context(), h.channel+":link:create", actor.ID, 5, 10*time.Minute)
	if err != nil {
		WriteError(w, err)
		return
	}
	if retry > 0 {
		h.server.writeRateLimited(w, h.channel+"_link_create", retry)
		return
	}
	state, code, err := h.accounts.CreateLink(r.Context(), actor)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, struct {
		store.LearningNotificationState
		StartURL string `json:"start_url"`
	}{state, h.startURL(code)})
}

func (h learningNotificationHandler) changeLink(w http.ResponseWriter, r *http.Request) {
	actor, allowed := h.actor(w, r)
	if !allowed {
		return
	}
	id := chi.URLParam(r, "requestID")
	var state store.LearningNotificationState
	var err error
	if r.Method == http.MethodDelete {
		state, err = h.accounts.CancelLink(r.Context(), actor, id)
	} else {
		if !h.canLink(w, actor) {
			return
		}
		cookie, cookieErr := r.Cookie(store.SessionCookieName)
		if cookieErr != nil {
			WriteError(w, ErrUnauthorized)
			return
		}
		state, err = h.accounts.ConfirmLink(r.Context(), actor, id, cookie.Value)
	}
	h.writeState(w, state, err)
}

func (h learningNotificationHandler) canLink(w http.ResponseWriter, actor domain.User) bool {
	if h.channel != "telegram" || !h.server.cfg.LearningTelegram.UseBridge || actor.Role != domain.RoleTutor {
		return true
	}
	if actor.MFAEnabled && actor.SessionMFA && actor.EmailVerified {
		return true
	}
	WriteJSON(w, http.StatusForbidden, map[string]AppError{"error": {
		Code: "telegram_tutor_mfa_required", Message: "Подтвердите почту и войдите с двухфакторной защитой.",
	}})
	return false
}

func (h learningNotificationHandler) setPreferences(w http.ResponseWriter, r *http.Request) {
	actor, allowed := h.actor(w, r)
	if !allowed {
		return
	}
	var input struct {
		Assignments *bool `json:"assignments"`
		Reviews     *bool `json:"reviews"`
		Lessons     *bool `json:"lessons"`
	}
	if err := decodeJSON(r, &input); err != nil || input.Assignments == nil || input.Reviews == nil || input.Lessons == nil {
		WriteError(w, ErrBadRequest)
		return
	}
	state, err := h.accounts.SetPreferences(r.Context(), actor, store.LearningNotificationPreferences{
		Assignments: *input.Assignments, Reviews: *input.Reviews, Lessons: *input.Lessons,
	})
	h.writeState(w, state, err)
}

func (h learningNotificationHandler) reserveLink(w http.ResponseWriter, r *http.Request) {
	if !h.enabled {
		WriteError(w, ErrNotFound)
		return
	}
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 || !validServiceBearer(headers[0], h.linkSecret) {
		WriteError(w, ErrUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var input telegram.LearningLinkRedemption
	if err := decodeJSON(r, &input); err != nil || input.UserID <= 0 || input.ChatID != input.UserID || !telegram.ValidLearningLinkCode(input.Code) {
		WriteError(w, ErrBadRequest)
		return
	}
	retry, err := h.server.store.ConsumeAuthLimits(r.Context(), []store.AuthLimit{
		{Scope: h.channel + ":link:redeem:chat", Subject: strconv.FormatInt(input.ChatID, 10), Maximum: 12, Window: time.Minute},
		{Scope: h.channel + ":link:redeem:global", Subject: "bot", Maximum: 600, Window: time.Minute},
	})
	if err != nil {
		WriteError(w, err)
		return
	}
	if retry > 0 {
		h.server.writeRateLimited(w, h.channel+"_link_redeem", retry)
		return
	}
	status, err := h.accounts.ReserveLink(r.Context(), input.Code, input.UserID, input.ChatID,
		learningNotificationDisplayName(input.DisplayName, h.label, input.UserID))
	if err != nil {
		h.writeError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{status})
}

func validServiceBearer(header, secret string) bool {
	value, found := strings.CutPrefix(header, "Bearer ")
	if !found || secret == "" {
		return false
	}
	got, want := sha256.Sum256([]byte(value)), sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func learningNotificationDisplayName(value, label string, userID int64) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, value)
	clean = strings.Join(strings.Fields(clean), " ")
	if clean == "" {
		return label + " ID " + strconv.FormatInt(userID, 10)
	}
	runes := []rune(clean)
	if len(runes) > 128 {
		clean = string(runes[:128])
	}
	return clean
}

func (h learningNotificationHandler) writeState(w http.ResponseWriter, state store.LearningNotificationState, err error) {
	if err != nil {
		h.writeError(w, err)
		return
	}
	state.Enabled = h.enabled
	WriteJSON(w, http.StatusOK, state)
}

func (h learningNotificationHandler) writeError(w http.ResponseWriter, err error) {
	var app AppError
	switch {
	case errors.Is(err, store.ErrTelegramAccountConflict), errors.Is(err, store.ErrVKAccountConflict):
		app = AppError{
			Code:    h.channel + "_account_conflict",
			Message: "Отключите прежнюю привязку " + h.label + " в настройках связанного аккаунта «Репета» и повторите подключение.",
			Status:  http.StatusConflict,
		}
	case errors.Is(err, store.ErrTelegramLinkExpired), errors.Is(err, store.ErrVKLinkExpired):
		app = AppError{
			Code:    h.channel + "_link_expired",
			Message: "Ссылка истекла. Создайте новую ссылку в настройках «Репета».",
			Status:  http.StatusConflict,
		}
	default:
		WriteError(w, err)
		return
	}
	WriteJSON(w, app.Status, map[string]AppError{"error": app})
}
