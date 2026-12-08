package vk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tutor-platform/services/core/internal/bottransport"
	"tutor-platform/services/core/internal/telegram"
)

const (
	LearningLinkEndpoint  = "/api/v1/internal/learning-vk/link/redeem"
	LearningLinkRefSource = "repet"
)

type LearningLinkRedemption = telegram.LearningLinkRedemption

func ValidLearningLinkCode(code string) bool { return telegram.ValidLearningLinkCode(code) }

type LearningBot struct {
	siteOrigin, settingsURL, secret string
	site                            *http.Client
	client                          *LearningBotClient
}

func NewLearningBot(internalURL, publicURL, secret string, client *LearningBotClient, siteTransport http.RoundTripper) (*LearningBot, error) {
	origin, serviceClient, err := bottransport.Client(internalURL, siteTransport)
	if err != nil {
		return nil, err
	}
	public, err := parseOrigin(publicURL)
	if err != nil || public.Scheme != "https" {
		return nil, errors.New("APP_PUBLIC_URL must be the HTTPS origin for VK buttons")
	}
	if client == nil || secret == "" {
		return nil, errors.New("VK polling client and link secret are required")
	}
	return &LearningBot{
		siteOrigin:  origin,
		settingsURL: strings.TrimSuffix(public.String(), "/") + "/settings?channel=vk#vk",
		secret:      secret,
		site:        serviceClient,
		client:      client,
	}, nil
}

type pollSession struct {
	Server string      `json:"server"`
	Key    string      `json:"key"`
	TS     json.Number `json:"ts"`
}

type pollResult struct {
	TS      json.Number  `json:"ts"`
	Failed  int          `json:"failed"`
	Updates []pollUpdate `json:"updates"`
}

type pollUpdate struct {
	Type    string `json:"type"`
	GroupID int64  `json:"group_id"`
	EventID string `json:"event_id"`
	Object  struct {
		Message *struct {
			ID             int64  `json:"id"`
			ConversationID int64  `json:"conversation_message_id"`
			FromID         int64  `json:"from_id"`
			PeerID         int64  `json:"peer_id"`
			Out            int    `json:"out"`
			Text           string `json:"text"`
			Ref            string `json:"ref"`
			RefSource      string `json:"ref_source"`
		} `json:"message"`
	} `json:"object"`
}

func (c *LearningBotClient) newPollSession(ctx context.Context) (pollSession, error) {
	var session pollSession
	err := c.call(ctx, "groups.getLongPollServer", url.Values{"group_id": {strconv.FormatInt(c.groupID, 10)}}, &session)
	if err != nil {
		return session, err
	}
	if session.Key == "" || !validPollCursor(session.TS) {
		return session, &BotAPIError{}
	}
	if _, err := c.pollURL(session.Server); err != nil {
		return session, err
	}
	return session, nil
}

func (c *LearningBotClient) pollURL(server string) (*url.URL, error) {
	u, err := parseNetworkURL(server)
	if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, &BotAPIError{Status: http.StatusBadGateway}
	}
	if c.emulator && u.Scheme+"://"+u.Host == c.origin {
		return u, nil
	}
	if !c.emulator && u.Scheme == "https" && (u.Port() == "" || u.Port() == "443") &&
		(strings.EqualFold(u.Hostname(), "lp.vk.com") || strings.EqualFold(u.Hostname(), "lp.vk.ru")) {
		return u, nil
	}
	return nil, &BotAPIError{Status: http.StatusBadGateway}
}

func (c *LearningBotClient) pollUpdates(ctx context.Context, session pollSession, cursor json.Number) (pollResult, error) {
	var result pollResult
	u, err := c.pollURL(session.Server)
	if err != nil {
		return result, err
	}
	u.RawQuery = url.Values{
		"act": {"a_check"}, "key": {session.Key}, "ts": {cursor.String()}, "wait": {"25"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, &BotAPIError{}
	}
	if err := readVKJSON(c.poll, req, &result); err != nil {
		return result, err
	}
	switch result.Failed {
	case 0, 1:
		if !validPollCursor(result.TS) {
			return result, &BotAPIError{}
		}
	case 2, 3:
	default:
		return result, &BotAPIError{}
	}
	return result, nil
}

func validPollCursor(cursor json.Number) bool {
	value, err := cursor.Int64()
	return err == nil && value >= 0
}

// Run consumes updates for one community. Notification workers send messages
// independently and do not poll the community inbox.
func (b *LearningBot) Run(ctx context.Context, log *slog.Logger) {
	var session pollSession
	var cursor json.Number
	for ctx.Err() == nil {
		if session.Key == "" {
			next, err := b.client.newPollSession(ctx)
			if err != nil {
				logPollFailure(ctx, log, err)
				continue
			}
			session = next
			if cursor == "" {
				cursor = session.TS
			}
		}
		result, err := b.client.pollUpdates(ctx, session, cursor)
		if err != nil {
			var api *BotAPIError
			if !errors.As(err, &api) || api.Status != http.StatusTooManyRequests {
				session = pollSession{}
			}
			logPollFailure(ctx, log, err)
			continue
		}
		if result.Failed != 0 {
			waitForPoll(ctx, 250*time.Millisecond)
		}
		switch result.Failed {
		case 0:
			for _, update := range result.Updates {
				if ctx.Err() != nil {
					return
				}
				if err := b.handleUpdate(ctx, update); err != nil && ctx.Err() == nil {
					log.Warn("learning VK command response failed", "error", err)
				}
			}
			cursor = result.TS
			if len(result.Updates) == 0 {
				waitForPoll(ctx, 250*time.Millisecond)
			}
		case 1:
			cursor = result.TS
		case 2:
			session = pollSession{}
		case 3:
			session = pollSession{}
			cursor = ""
		}
	}
}

func logPollFailure(ctx context.Context, log *slog.Logger, err error) {
	if ctx.Err() != nil {
		return
	}
	log.Warn("learning VK update polling failed", "error", err)
	delay := 3 * time.Second
	var api *BotAPIError
	if errors.As(err, &api) {
		delay = max(delay, api.RetryAfter)
	}
	waitForPoll(ctx, delay)
}

func waitForPoll(ctx context.Context, duration time.Duration) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

func (b *LearningBot) handleUpdate(ctx context.Context, update pollUpdate) error {
	message := update.Object.Message
	if update.Type != "message_new" || update.GroupID != b.client.groupID || message == nil ||
		message.Out != 0 || message.FromID <= 0 || message.PeerID != message.FromID {
		return nil
	}

	var reply string
	if message.RefSource == LearningLinkRefSource {
		if ValidLearningLinkCode(message.Ref) {
			reply = b.reserveLink(ctx, message.Ref, message.FromID)
		} else {
			reply = "Ссылка недействительна. Вернитесь в «Репет» и начните подключение заново."
		}
	} else {
		switch strings.ToLower(strings.TrimSpace(message.Text)) {
		case "/start", "/help", "начать", "помощь":
			reply = "Чтобы получать уведомления ВК, откройте «Репет» → «Подключить уведомления» и выберите ВК."
		default:
			return nil
		}
	}
	hash := fnv.New32a()
	_, _ = io.WriteString(hash, strconv.FormatInt(message.PeerID, 10)+"/"+update.EventID+"/"+
		strconv.FormatInt(message.ConversationID, 10)+"/"+strconv.FormatInt(message.ID, 10))
	randomID := int64(hash.Sum32()%randomIDHalfMax)*2 + 1
	return b.client.send(ctx, message.PeerID, randomID, reply, "Открыть настройки", b.settingsURL)
}

func (b *LearningBot) reserveLink(ctx context.Context, code string, userID int64) string {
	const unavailable = "Сайт сейчас недоступен. Повторите подключение в «Репете» чуть позже."
	body, err := json.Marshal(LearningLinkRedemption{
		Code: code, UserID: userID, ChatID: userID, DisplayName: "ВК ID " + strconv.FormatInt(userID, 10),
	})
	if err != nil {
		return unavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.siteOrigin+LearningLinkEndpoint, bytes.NewReader(body))
	if err != nil {
		return unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.secret)
	res, err := b.site.Do(req) // #nosec G704 -- The site is an operator-configured origin. Redirects are disabled.
	if err != nil {
		return unavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		var result struct {
			Status string `json:"status"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result) == nil {
			switch result.Status {
			case "reserved":
				return "Вернитесь в кабинет «Репета» и подтвердите подключение ВК."
			case "linked":
				return "ВК уже подключён. Уведомления можно изменить в настройках «Репета»."
			}
		}
	case http.StatusBadRequest, http.StatusNotFound:
		return "Ссылка недоступна. Вернитесь в «Репет» и начните подключение заново."
	case http.StatusConflict:
		return "Срок ссылки истёк. Вернитесь в «Репет» и начните подключение заново."
	case http.StatusTooManyRequests:
		return "Слишком много попыток. Попробуйте через минуту."
	}
	return unavailable
}
