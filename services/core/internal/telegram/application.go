package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type ApplicationSender struct {
	client   *http.Client
	endpoint string
	chatID   int64
	inboxURL string
	actions  bool
}

func NewApplicationSender(token string, chatID int64, siteOrigin string, actions bool, transport http.RoundTripper) *ApplicationSender {
	return newApplicationSender(newBotHTTPClient(transport), botEndpoint(token, "sendMessage"), chatID, siteOrigin, actions)
}

func (c *LearningBotClient) ApplicationSender(chatID int64, siteOrigin string, actions bool) *ApplicationSender {
	return newApplicationSender(c.send, c.endpoint("sendMessage"), chatID, siteOrigin, actions)
}

func newApplicationSender(client *http.Client, endpoint string, chatID int64, siteOrigin string, actions bool) *ApplicationSender {
	return &ApplicationSender{
		client:   client,
		endpoint: endpoint,
		chatID:   chatID,
		inboxURL: strings.TrimRight(siteOrigin, "/") + "/dashboard#tutor-applications",
		actions:  actions,
	}
}

func botEndpoint(token, method string) string {
	return "https://api.telegram.org/bot" + url.PathEscape(token) + "/" + method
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
	keyboard := make([][]map[string]string, 0, 2)
	if s.actions && platform.ValidUUID(application.ID) {
		keyboard = append(keyboard, []map[string]string{
			{"text": "Связался", "callback_data": "app:" + application.ID + ":contacted"},
			{"text": "Записал", "callback_data": "app:" + application.ID + ":booked"},
		})
	}
	keyboard = append(keyboard, []map[string]string{{"text": "Открыть заявки на сайте", "url": s.inboxURL}})
	payload := map[string]any{
		"chat_id":              s.chatID,
		"text":                 "Репет · Новая заявка на пробный урок. Подробности в кабинете.",
		"protect_content":      true,
		"link_preview_options": map[string]bool{"is_disabled": true},
		"reply_markup":         map[string]any{"inline_keyboard": keyboard},
	}
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return errors.New("telegram notification encoding failed")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return errors.New("telegram notification request failed")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request) // #nosec G704 -- The host is fixed or a validated development emulator, and redirects are disabled.
	if err != nil {
		return errors.New("telegram notification transport failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("telegram notification was rejected")
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<10)).Decode(&result); err != nil || !result.OK {
		return errors.New("telegram notification was not acknowledged")
	}
	return nil
}
