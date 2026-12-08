package telegram

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type PairingPoller struct {
	client   *http.Client
	endpoint string
	offset   int64
}

func NewPairingPoller(token string, transport http.RoundTripper) *PairingPoller {
	return &PairingPoller{
		client:   newBotHTTPClient(transport),
		endpoint: botEndpoint(token, "getUpdates"),
	}
}

type pairingUpdate struct {
	ID      int64 `json:"update_id"`
	Message struct {
		Text string `json:"text"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From struct {
			ID    int64 `json:"id"`
			IsBot bool  `json:"is_bot"`
		} `json:"from"`
	} `json:"message"`
}

func (p *PairingPoller) Poll(ctx context.Context, code string) (int64, error) {
	body, err := json.Marshal(map[string]any{
		"offset": p.offset, "timeout": 2, "limit": 25, "allowed_updates": []string{"message"},
	})
	if err != nil {
		return 0, errors.New("telegram pairing request could not be encoded")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("telegram pairing request could not be created")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := p.client.Do(request) // #nosec G704 -- The HTTPS host is fixed, the configured token is a path segment, and redirects are disabled.
	if err != nil {
		return 0, errors.New("telegram pairing request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, errors.New("telegram pairing request was rejected")
	}
	var result struct {
		OK      bool            `json:"ok"`
		Updates []pairingUpdate `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil || !result.OK {
		return 0, errors.New("telegram pairing response could not be read")
	}
	for _, update := range result.Updates {
		message := update.Message
		fields := strings.Fields(message.Text)
		if message.Chat.Type == "private" && message.Chat.ID > 0 && message.From.ID == message.Chat.ID && !message.From.IsBot &&
			code != "" && len(fields) == 2 && fields[0] == "/start" && subtle.ConstantTimeCompare([]byte(fields[1]), []byte(code)) == 1 {
			// Keep this update unacknowledged until PostgreSQL saves the connection.
			return message.Chat.ID, nil
		}
		p.offset = max(p.offset, update.ID+1)
	}
	return 0, nil
}
