package vk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	apiOrigin       = "https://api.vk.com"
	apiVersion      = "5.199"
	randomIDHalfMax = 1_073_741_823
)

// BotAPIError contains no API response text, request URL or credentials. A zero
// status means the outcome is unknown and the delivery may be retried.
type BotAPIError struct {
	Status     int
	RetryAfter time.Duration
}

func (e *BotAPIError) Error() string {
	if e.Status == 0 {
		return "VK request was not acknowledged"
	}
	return fmt.Sprintf("VK request failed (status %d)", e.Status)
}

type LearningBotClient struct {
	groupID       int64
	token, origin string
	emulator      bool
	api, poll     *http.Client
}

func NewLearningBotClient(groupID int64, token, origin string, client *http.Client) *LearningBotClient {
	c := &LearningBotClient{
		groupID: groupID, token: token, origin: apiOrigin,
		api: newHTTPClient(client, 5*time.Second), poll: newHTTPClient(client, 35*time.Second),
	}
	if origin != "" {
		u, err := parseOrigin(origin)
		if err != nil || !loopback(u) {
			c.origin = ""
			return c
		}
		c.origin = strings.TrimSuffix(u.String(), "/")
		c.emulator = true
	}
	return c
}

func newHTTPClient(input *http.Client, timeout time.Duration) *http.Client {
	var client http.Client
	if input != nil {
		client = *input
	}
	client.Timeout = timeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func parseOrigin(raw string) (*url.URL, error) {
	u, err := parseNetworkURL(raw)
	if err != nil {
		return nil, err
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return nil, fmt.Errorf("expected an HTTP or HTTPS origin")
	}
	return u, nil
}

func parseNetworkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" || u.Opaque != "" {
		return nil, fmt.Errorf("invalid HTTP or HTTPS URL")
	}
	return u, nil
}

func loopback(u *url.URL) bool {
	return strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
}

func (c *LearningBotClient) SendNotification(ctx context.Context, chatID, deliveryID int64, text, label, target string) error {
	if deliveryID <= 0 {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	// VK requires a positive 32-bit random_id. Keep notification IDs even and
	// command reply IDs odd so the two send paths cannot deduplicate each other.
	randomID := ((deliveryID-1)%randomIDHalfMax + 1) * 2
	return c.send(ctx, chatID, randomID, text, label, target)
}

func (c *LearningBotClient) send(ctx context.Context, chatID, randomID int64, text, label, target string) error {
	if chatID <= 0 || randomID <= 0 || text == "" || (label == "") != (target == "") {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	form := url.Values{
		"peer_id":          {strconv.FormatInt(chatID, 10)},
		"random_id":        {strconv.FormatInt(randomID, 10)},
		"message":          {text},
		"dont_parse_links": {"1"},
	}
	if target != "" {
		u, err := parseNetworkURL(target)
		if err != nil || u.Scheme != "https" {
			return &BotAPIError{Status: http.StatusBadRequest}
		}
		keyboard, err := json.Marshal(map[string]any{
			"inline": true,
			"buttons": [][]map[string]map[string]string{
				{{"action": {"type": "open_link", "label": label, "link": target}}},
			},
		})
		if err != nil {
			return &BotAPIError{Status: http.StatusBadRequest}
		}
		form.Set("keyboard", string(keyboard))
	}
	var messageID int64
	if err := c.call(ctx, "messages.send", form, &messageID); err != nil {
		return err
	}
	if messageID <= 0 {
		return &BotAPIError{}
	}
	return nil
}

func (c *LearningBotClient) call(ctx context.Context, method string, form url.Values, output any) error {
	if c.origin == "" || c.groupID <= 0 || c.token == "" {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	form.Set("access_token", c.token)
	form.Set("v", apiVersion)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"/method/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return &BotAPIError{Status: http.StatusBadRequest}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var envelope struct {
		Response json.RawMessage `json:"response"`
		Error    *struct {
			Code int `json:"error_code"`
		} `json:"error"`
	}
	if err := readVKJSON(c.api, req, &envelope); err != nil {
		return err
	}
	if envelope.Error != nil {
		return apiError(envelope.Error.Code)
	}
	if len(envelope.Response) == 0 || string(envelope.Response) == "null" || json.Unmarshal(envelope.Response, output) != nil {
		return &BotAPIError{}
	}
	return nil
}

func apiError(code int) error {
	switch code {
	case 6, 9, 29:
		return &BotAPIError{Status: http.StatusTooManyRequests, RetryAfter: 3 * time.Second}
	case 5, 7, 10, 15, 27, 28:
		return &BotAPIError{Status: http.StatusBadGateway}
	case 900, 901, 902, 936, 945:
		return &BotAPIError{Status: http.StatusForbidden}
	default:
		return &BotAPIError{Status: http.StatusBadRequest}
	}
}

func readVKJSON(client *http.Client, req *http.Request, output any) error {
	res, err := client.Do(req) // #nosec G704 -- Calls use the fixed VK API, its validated Long Poll endpoint, or a loopback emulator. Redirects are disabled.
	if err != nil {
		return &BotAPIError{}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		switch res.StatusCode {
		case http.StatusTooManyRequests:
			return &BotAPIError{Status: res.StatusCode, RetryAfter: vkRetryAfter(res.Header.Get("Retry-After"))}
		case http.StatusRequestTimeout:
			return &BotAPIError{Status: res.StatusCode}
		default:
			// An HTTP gateway failure says nothing about this recipient.
			return &BotAPIError{Status: http.StatusBadGateway}
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(output); err != nil {
		return &BotAPIError{}
	}
	return nil
}

func vkRetryAfter(value string) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Duration(min(max(1, seconds), 86400)) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil {
		return min(max(time.Second, time.Until(when)), 24*time.Hour)
	}
	return 3 * time.Second
}
