package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/telegram"
)

type telegramPortalChatKey struct{}

func (s *Server) telegramPortalRoutes(r chi.Router) {
	r.Route(telegram.BridgeEndpoint+"/portal", func(api chi.Router) {
		api.Use(s.authenticateTelegramPortal)
		api.Get("/menu", s.telegramPortalMenu)
		api.Get("/records", s.telegramPortalRecords)
		api.Get("/receipt-targets", s.telegramPortalTargets)
		api.Post("/receipt", s.telegramPortalReceipt)
	})
}

func (s *Server) telegramPortalRecords(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	for name, values := range query {
		if (name != "section" && name != "student_id" && name != "offset") || len(values) != 1 {
			WriteError(w, ErrBadRequest)
			return
		}
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	id := r.Context().Value(telegramPortalChatKey{}).(int64)
	page, err := s.store.TelegramRecords(r.Context(), id, query.Get("section"), query.Get("student_id"), offset)
	catalogRespond(w, http.StatusOK, page, err)
}

func (s *Server) authenticateTelegramPortal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hasTelegramBridgeCredential(r) {
			WriteError(w, ErrUnauthorized)
			return
		}
		id, ok := telegramPrivateChatID(r)
		if !ok {
			WriteError(w, ErrForbidden)
			return
		}
		retry, err := s.authLimits.ConsumeAuthLimit(r.Context(), "telegram:portal", strconv.FormatInt(id, 10), 60, time.Minute)
		if err != nil {
			WriteError(w, err)
			return
		}
		if retry > 0 {
			s.writeRateLimited(w, "telegram_portal", retry)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), telegramPortalChatKey{}, id)))
	})
}

func (s *Server) telegramPortalMenu(w http.ResponseWriter, r *http.Request) {
	id := r.Context().Value(telegramPortalChatKey{}).(int64)
	menu, err := s.store.TelegramMenu(r.Context(), id)
	catalogRespond(w, http.StatusOK, menu, err)
}

func (s *Server) telegramPortalTargets(w http.ResponseWriter, r *http.Request) {
	id := r.Context().Value(telegramPortalChatKey{}).(int64)
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	targets, err := s.store.TelegramReceiptTargets(r.Context(), id, offset)
	catalogRespond(w, http.StatusOK, targets, err)
}

func (s *Server) telegramPortalReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.Context().Value(telegramPortalChatKey{}).(int64)
	var input domain.TelegramReceiptAction
	r.Body = http.MaxBytesReader(w, r.Body, 704<<10)
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	draft, err := s.store.TelegramReceipt(r.Context(), id, input)
	catalogRespond(w, http.StatusOK, draft, err)
}
