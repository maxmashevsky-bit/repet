package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BotAPIError deliberately excludes the request URL, Telegram description and
// response body. A zero Status means the request outcome is unknown.
type BotAPIError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *BotAPIError) Error() string {
	if e.Status == 0 {
		return "Telegram request was not acknowledged"
	}
	return fmt.Sprintf("Telegram request failed (status %d)", e.Status)
}

type LearningBotClient struct {
	token, origin string
	send, poll    *http.Client
}

func NewLearningBotClient(token, baseURL string, client *http.Client) *LearningBotClient {
	send := *newBotHTTPClient(nil)
	if client != nil {
		send = *client
		send.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	if send.Timeout <= 0 {
		send.Timeout = 5 * time.Second
	}
	poll := send
	poll.Timeout = 35 * time.Second
	return &LearningBotClient{token: token, origin: strings.TrimSuffix(baseURL, "/"), send: &send, poll: &poll}
}

func (c *LearningBotClient) Send(ctx context.Context, chatID int64, messageText, buttonText, href string) error {
	if chatID == 0 || messageText == "" || (buttonText == "") != (href == "") {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	body := map[string]any{
		"chat_id":              chatID,
		"text":                 messageText,
		"protect_content":      true,
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if href != "" {
		u, err := url.Parse(href)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return &BotAPIError{Status: http.StatusBadRequest}
		}
		body["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{
			{{"text": buttonText, "url": href}},
		}}
	}
	return c.request(ctx, c.send, "sendMessage", body, nil)
}

func (c *LearningBotClient) request(ctx context.Context, client *http.Client, method string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(method), bytes.NewReader(body))
	if err != nil {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req) // #nosec G704 -- Host is validated operator config or Telegram; methods are fixed and redirects are disabled.
	if err != nil {
		return &BotAPIError{}
	}
	defer res.Body.Close()

	var envelope struct {
		OK         bool            `json:"ok"`
		Result     json.RawMessage `json:"result"`
		ErrorCode  int             `json:"error_code"`
		Parameters struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&envelope)
	if res.StatusCode == http.StatusOK && decodeErr == nil && envelope.OK {
		if output != nil && json.Unmarshal(envelope.Result, output) != nil {
			return &BotAPIError{}
		}
		return nil
	}
	status := res.StatusCode
	if status == http.StatusOK {
		status = 0
		if envelope.ErrorCode >= 400 && envelope.ErrorCode <= 599 {
			status = envelope.ErrorCode
		}
	}
	if status != http.StatusTooManyRequests {
		return &BotAPIError{Status: status}
	}
	return &BotAPIError{Status: status, RetryAfter: max(
		telegramRetrySeconds(envelope.Parameters.RetryAfter),
		telegramRetryHeader(res.Header.Get("Retry-After")),
	)}
}

func (c *LearningBotClient) endpoint(method string) string {
	if c.origin != "" {
		return c.origin + "/bot" + url.PathEscape(c.token) + "/" + method
	}
	return botEndpoint(c.token, method)
}

func telegramRetryHeader(value string) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return telegramRetrySeconds(seconds)
	}
	if when, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(when))
	}
	return 0
}

func telegramRetrySeconds(seconds int64) time.Duration {
	return time.Duration(min(max(seconds, 0), (1<<63-1)/int64(time.Second))) * time.Second
}
