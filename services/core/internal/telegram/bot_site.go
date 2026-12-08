package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"tutor-platform/services/core/internal/bottransport"
)

const BridgeEndpoint = "/api/v1/internal/telegram"

var bridgeSecretPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)

type botSite struct {
	origin string
	secret string
	client *http.Client
}

func newBotSite(internalURL, secret string, transport http.RoundTripper) (*botSite, error) {
	if !bridgeSecretPattern.MatchString(secret) {
		return nil, errors.New("invalid Telegram bridge credential")
	}
	origin, client, err := bottransport.Client(internalURL, transport)
	if err != nil {
		return nil, err
	}
	return &botSite{origin: origin, secret: secret, client: client}, nil
}

type botStatusError int

func (botStatusError) Error() string { return "site rejected the Telegram bridge request" }

// post retries writes that carry an idempotency key in the body or headers.
func (s *botSite) post(ctx context.Context, chatID int64, path string, input, output any, key string) error {
	err := s.request(ctx, chatID, http.MethodPost, path, input, output, key)
	var status botStatusError
	if err == nil || ctx.Err() != nil || (errors.As(err, &status) && status < 500) {
		return err
	}
	return s.request(ctx, chatID, http.MethodPost, path, input, output, key)
}

func (s *botSite) request(ctx context.Context, chatID int64, method, path string, input, output any, key string) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return errors.New("site request encoding failed")
		}
		body = bytes.NewReader(data)
	}
	r, err := http.NewRequestWithContext(ctx, method, s.origin+BridgeEndpoint+path, body)
	if err != nil {
		return errors.New("site request creation failed")
	}
	r.Header.Set("Accept", "application/json")
	if input != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Authorization", "Bearer "+s.secret)
	r.Header.Set("X-Telegram-Private-Chat-Id", strconv.FormatInt(chatID, 10))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	res, err := s.client.Do(r) // #nosec G704 -- The site origin is validated operator configuration; paths are fixed and redirects are disabled.
	if err != nil {
		return errors.New("site request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return botStatusError(res.StatusCode)
	}
	if output != nil && json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(output) != nil {
		return errors.New("site response could not be read")
	}
	return nil
}

func botSiteError(err error) string {
	var status botStatusError
	if errors.As(err, &status) {
		switch int(status) {
		case http.StatusBadRequest:
			return "Проверьте введённые данные."
		case http.StatusUnauthorized, http.StatusForbidden:
			return "Доступ к этой операции не настроен."
		case http.StatusNotFound:
			return "Запись или операция недоступна."
		case http.StatusConflict:
			return "Сайт сообщил о конфликте. Откройте свежий список и проверьте данные."
		case http.StatusTooManyRequests:
			return "Слишком много запросов. Попробуйте позже."
		}
	}
	return "Сайт сейчас не ответил. Попробуйте позже."
}
