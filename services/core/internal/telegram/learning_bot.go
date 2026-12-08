package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const LearningLinkEndpoint = "/api/v1/internal/learning-telegram/link"

var learningLinkCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func ValidLearningLinkCode(value string) bool { return learningLinkCodePattern.MatchString(value) }

type LearningLinkRedemption struct {
	Code        string `json:"code"`
	UserID      int64  `json:"user_id"`
	ChatID      int64  `json:"chat_id"`
	DisplayName string `json:"display_name"`
}

type LearningBot struct {
	username, settingsURL string
	site                  *botSite
	client                *LearningBotClient
}

func NewLearningBot(internalURL, publicURL, username, secret string, client *LearningBotClient, siteTransport http.RoundTripper) (*LearningBot, error) {
	site, err := newBotSite(internalURL, secret, siteTransport)
	if err != nil {
		return nil, err
	}
	origin, err := url.Parse(publicURL)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		(origin.EscapedPath() != "" && origin.EscapedPath() != "/") {
		return nil, errors.New("APP_PUBLIC_URL must be the HTTPS origin for Telegram buttons")
	}
	return &LearningBot{username: username, settingsURL: strings.TrimSuffix(origin.String(), "/") + "/settings?channel=telegram#telegram",
		site: site, client: client}, nil
}

// CheckConnection verifies the bot behind the settings links without consuming updates.
func (b *LearningBot) CheckConnection(ctx context.Context) error {
	var profile struct {
		botUser
		Username        string   `json:"username"`
		ActiveUsernames []string `json:"active_usernames"`
	}
	if err := b.client.request(ctx, b.client.send, "getMe", struct{}{}, &profile); err != nil {
		return fmt.Errorf("could not verify the Telegram bot token: %w", err)
	}
	matches := strings.EqualFold(profile.Username, b.username) || slices.ContainsFunc(profile.ActiveUsernames, func(alias string) bool {
		return strings.EqualFold(alias, b.username)
	})
	if !profile.IsBot || !matches {
		return errors.New("LEARNING_TELEGRAM_BOT_USERNAME does not match the bot returned by Telegram")
	}

	var webhook struct {
		URL *string `json:"url"`
	}
	if err := b.client.request(ctx, b.client.send, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		return fmt.Errorf("could not verify the Telegram webhook: %w", err)
	}
	if webhook.URL == nil {
		return errors.New("Telegram did not return the webhook status")
	}
	if *webhook.URL != "" {
		return errors.New("the Telegram bot has an active webhook; getUpdates requires the webhook to be removed")
	}
	return nil
}

type learningBotUpdate struct {
	ID      int64       `json:"update_id"`
	Message *botMessage `json:"message"`
}

// Run is the sole update consumer for the learning bot token. Notification
// workers use sendMessage independently and never poll updates.
func (b *LearningBot) Run(ctx context.Context, log *slog.Logger) {
	var offset int64
	for ctx.Err() == nil {
		var updates []learningBotUpdate
		err := b.client.request(ctx, b.client.poll, "getUpdates", map[string]any{
			"offset": offset, "limit": 20, "timeout": 25, "allowed_updates": []string{"message"},
		}, &updates)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("learning Telegram update polling failed", "error", err)
			}
			delay := 3 * time.Second
			var telegramErr *BotAPIError
			if errors.As(err, &telegramErr) {
				delay = max(delay, telegramErr.RetryAfter)
			}
			waitForLearningPoll(ctx, delay)
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return
			}
			if update.ID <= 0 || update.ID < offset {
				continue
			}
			if err := b.handleUpdate(ctx, update); err != nil && ctx.Err() == nil {
				log.Warn("learning Telegram command response failed", "update_id", update.ID, "error", err)
			}
			offset = update.ID + 1
		}
		if len(updates) == 0 {
			waitForLearningPoll(ctx, 250*time.Millisecond)
		}
	}
}

func waitForLearningPoll(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

func (b *LearningBot) handleUpdate(ctx context.Context, update learningBotUpdate) error {
	message := update.Message
	if message == nil || message.From.ID <= 0 || message.From.IsBot {
		return nil
	}
	args := strings.Fields(message.Text)
	if len(args) == 0 {
		return nil
	}
	command, target, addressed := strings.Cut(args[0], "@")
	if (command != "/start" && command != "/help") || addressed && !strings.EqualFold(target, b.username) {
		return nil
	}
	if !message.Chat.isDirectFrom(message.From) {
		if message.Chat.ID < 0 && (message.Chat.Type == "group" || message.Chat.Type == "supergroup") {
			return b.client.Send(ctx, message.Chat.ID, "Подключить Telegram можно в личном чате с ботом.",
				"Открыть личный чат", "https://t.me/"+b.username)
		}
		return nil
	}

	text := "В кабинете «Репет» откройте настройки Telegram. Там можно подключить бота и выбрать уведомления."
	if command == "/start" && len(args) > 1 {
		text = b.startReply(ctx, message, args)
	}
	return b.client.Send(ctx, message.Chat.ID, text, "Открыть настройки", b.settingsURL)
}

func (b *LearningBot) startReply(ctx context.Context, message *botMessage, args []string) string {
	if len(args) != 2 || !ValidLearningLinkCode(args[1]) {
		return "Ссылка недействительна. Создайте новую в настройках «Репета»."
	}
	display := strings.TrimSpace(message.From.FirstName + " " + message.From.LastName)
	if message.From.Username != "" {
		name := []rune(display)
		if len(name) > 90 {
			display = strings.TrimSpace(string(name[:90])) + "…"
		}
		display = strings.TrimSpace(display + " (@" + message.From.Username + ")")
	}
	return b.reserveLink(ctx, LearningLinkRedemption{
		Code: args[1], UserID: message.From.ID, ChatID: message.Chat.ID, DisplayName: display,
	})
}

func (b *LearningBot) reserveLink(ctx context.Context, input LearningLinkRedemption) string {
	body, err := json.Marshal(input)
	if err != nil {
		return "Сайт сейчас не ответил. Попробуйте позже."
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.site.origin+LearningLinkEndpoint, bytes.NewReader(body))
	if err != nil {
		return "Сайт сейчас не ответил. Попробуйте позже."
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.site.secret)
	res, err := b.site.client.Do(req) // #nosec G704 -- Origin is validated operator configuration and redirects are disabled.
	if err != nil {
		return "Сайт сейчас не ответил. Попробуйте позже."
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		var reply struct {
			Status string `json:"status"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&reply) == nil {
			switch reply.Status {
			case "linked":
				return "Telegram уже подключён. Уведомления можно изменить в настройках «Репета»."
			case "reserved":
				return "Вернитесь в настройки «Репета» и подтвердите подключение."
			}
		}
	case http.StatusNotFound, http.StatusBadRequest:
		return "Ссылка недоступна. Создайте новую в настройках «Репета»."
	case http.StatusConflict:
		return "Ссылка истекла. Создайте новую в настройках «Репета»."
	case http.StatusTooManyRequests:
		return "Слишком много попыток. Попробуйте через минуту."
	}
	return "Сайт сейчас не ответил. Попробуйте позже."
}
