package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
)

type ApplicationSender struct {
	client   *http.Client
	endpoint string
	chatID   int64
}

func NewApplicationSender(token string, chatID int64, transport http.RoundTripper) *ApplicationSender {
	return &ApplicationSender{
		client:   newBotHTTPClient(transport),
		endpoint: "https://api.telegram.org/bot" + token + "/sendMessage",
		chatID:   chatID,
	}
}

func newBotHTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (s *ApplicationSender) Send(ctx context.Context, application domain.TutorApplication) error {
	parts := []string{
		"Репет · Новая заявка на пробный урок",
		"",
		"Имя: " + application.Name,
		"Контакт: " + application.Contact,
		"Цель: " + domain.TutorApplicationGoalLabel(application.Goal),
	}
	if application.Grade != "" {
		parts = append(parts, "Класс или курс: "+application.Grade)
	}
	parts = append(parts, "", "Заявка сохранена в кабинете «Репет».")
	requestBody, err := json.Marshal(map[string]any{
		"chat_id":              s.chatID,
		"text":                 strings.Join(parts, "\n"),
		"protect_content":      true,
		"link_preview_options": map[string]bool{"is_disabled": true},
	})
	if err != nil {
		return errors.New("Telegram notification encoding failed")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return errors.New("Telegram notification request failed")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		return errors.New("Telegram notification transport failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("Telegram notification was rejected")
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<10)).Decode(&result); err != nil || !result.OK {
		return errors.New("Telegram notification was not acknowledged")
	}
	return nil
}
