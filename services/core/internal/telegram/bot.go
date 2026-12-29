package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
)

var botTokenPattern = regexp.MustCompile(`^[0-9]{5,16}:[A-Za-z0-9_-]{20,100}$`)

type Bot struct {
	client            *http.Client
	pollClient        *http.Client
	site              *botSite
	publicURL         string
	token             string
	ownerChatID       int64
	learning          *LearningBot
	applicationAccess domain.TelegramApplicationAccess
}

// NewBot connects a Telegram process to the private bot API and builds links to the web cabinet.
func NewBot(internalURL, publicURL, secret, token string, ownerChatID int64, transport http.RoundTripper) (*Bot, error) {
	if ownerChatID <= 0 || !botTokenPattern.MatchString(token) {
		return nil, errors.New("invalid Telegram token or owner chat ID")
	}
	public, err := url.Parse(publicURL)
	if err != nil || public.Hostname() == "" || public.User != nil || public.Opaque != "" || public.RawQuery != "" || public.ForceQuery || public.Fragment != "" ||
		(public.EscapedPath() != "" && public.EscapedPath() != "/") ||
		(public.Scheme != "https" && !(public.Scheme == "http" && (strings.EqualFold(public.Hostname(), "localhost") || net.ParseIP(public.Hostname()).IsLoopback()))) {
		return nil, errors.New("APP_PUBLIC_URL must be an HTTPS origin or an HTTP loopback origin")
	}
	site, err := newBotSite(internalURL, secret, transport)
	if err != nil {
		return nil, err
	}
	poller := newBotHTTPClient(transport)
	poller.Timeout = 35 * time.Second
	return &Bot{client: newBotHTTPClient(transport), pollClient: poller, site: site, publicURL: strings.TrimSuffix(public.String(), "/"), token: token, ownerChatID: ownerChatID}, nil
}

// SetApplicationAccess aligns application commands with the private API policy.
func (bot *Bot) SetApplicationAccess(access domain.TelegramApplicationAccess) {
	bot.applicationAccess = access
}

// EnableLearningNotifications handles website links in the existing update consumer.
func (bot *Bot) EnableLearningNotifications(username, linkSecret, apiURL string) error {
	if linkSecret == bot.site.secret {
		return errors.New("the learning link secret must differ from the Telegram bridge secret")
	}
	client := NewLearningBotClient(bot.token, apiURL, bot.client)
	learning, err := NewLearningBot(bot.site.origin, bot.publicURL, username, linkSecret, client, bot.site.client.Transport)
	if err == nil {
		bot.learning = learning
	}
	return err
}

func (bot *Bot) CheckLearningConnection(ctx context.Context) error {
	if bot.learning == nil {
		return errors.New("learning notifications are not configured")
	}
	return bot.learning.CheckConnection(ctx)
}

type botUpdate struct {
	ID       int64        `json:"update_id"`
	Message  *botMessage  `json:"message"`
	Callback *botCallback `json:"callback_query"`
}

type botUser struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type botChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type botMessage struct {
	Chat     botChat          `json:"chat"`
	From     botUser          `json:"from"`
	Text     string           `json:"text"`
	Photo    []botReceiptFile `json:"photo"`
	Document *botReceiptFile  `json:"document"`
}

type botCallback struct {
	ID      string      `json:"id"`
	From    botUser     `json:"from"`
	Message *botMessage `json:"message"`
	Data    string      `json:"data"`
}

func (chat botChat) isDirectFrom(sender botUser) bool {
	return chat.Type == "private" && chat.ID > 0 && sender.ID == chat.ID && !sender.IsBot
}

// Run consumes Telegram updates until ctx is canceled. The API notifier uses
// sendMessage independently and does not need to consume this bot's updates.
func (bot *Bot) Run(ctx context.Context, log *slog.Logger) {
	var offset int64
	for ctx.Err() == nil {
		var updates []botUpdate
		err := bot.telegramRequest(ctx, bot.pollClient, "getUpdates", map[string]any{
			"offset": offset, "limit": 20, "timeout": 25,
			"allowed_updates": []string{"message", "callback_query"},
		}, &updates)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("Telegram update polling failed", "error", err)
				backoff := 3 * time.Second
				var providerError *BotAPIError
				if errors.As(err, &providerError) {
					backoff = max(backoff, providerError.RetryAfter)
				}
				select {
				case <-ctx.Done():
				case <-time.After(backoff):
				}
			}
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return
			}
			if update.ID <= 0 || update.ID < offset {
				continue
			}
			if err := bot.handleUpdate(ctx, update); err != nil && ctx.Err() == nil {
				log.Warn("Telegram command response could not be delivered", "error", err)
			}
			offset = update.ID + 1
		}
	}
}

func (bot *Bot) handleUpdate(ctx context.Context, update botUpdate) error {
	if update.Callback != nil {
		callback := update.Callback
		if callback.Message == nil || !callback.Message.Chat.isDirectFrom(callback.From) || callback.ID == "" {
			return nil
		}
		if bot.learning != nil && (strings.HasPrefix(callback.Data, "menu:") || strings.HasPrefix(callback.Data, "r:")) {
			// Telegram can expire the callback acknowledgement while the receipt draft is still valid.
			_ = bot.answerCallback(ctx, callback.ID, "")
			return bot.sendReply(ctx, callback.From.ID, bot.portalCallback(ctx, callback.From.ID, callback.Data))
		}
		if callback.From.ID != bot.ownerChatID {
			return nil
		}
		data, isApplication := strings.CutPrefix(callback.Data, "app:")
		id, value, hasStatus := strings.Cut(data, ":")
		text := "Эта кнопка больше не действует."
		if isApplication && hasStatus && (value == "contacted" || value == "booked") {
			text = bot.changeApplicationStatus(ctx, callback.From.ID, id, value)
		}
		return bot.answerCallback(ctx, callback.ID, text)
	}
	message := update.Message
	if message == nil || !message.Chat.isDirectFrom(message.From) {
		return nil
	}
	parts := strings.Fields(message.Text)
	if len(parts) == 0 || !strings.HasPrefix(parts[0], "/") {
		if bot.learning != nil {
			return bot.sendReply(ctx, message.Chat.ID, bot.receiptMessage(ctx, message))
		}
		return nil
	}
	command, target, addressed := strings.Cut(parts[0], "@")
	if bot.learning != nil {
		if addressed && !strings.EqualFold(target, bot.learning.username) {
			return nil
		}
		switch command {
		case "/start":
			if len(parts) > 1 {
				text := bot.learning.startReply(ctx, message, parts)
				return bot.sendReply(ctx, message.Chat.ID, portalReply(text,
					[]botButton{{Text: "Открыть настройки", URL: bot.learning.settingsURL}}, menuButton()))
			}
			return bot.sendReply(ctx, message.Chat.ID, bot.portalMenu(ctx, message.Chat.ID))
		case "/menu", "/help":
			return bot.sendReply(ctx, message.Chat.ID, bot.portalMenu(ctx, message.Chat.ID))
		case "/receipt":
			return bot.sendReply(ctx, message.Chat.ID, bot.receiptTargets(ctx, message.Chat.ID, 0))
		case "/calendar":
			return bot.sendReply(ctx, message.Chat.ID, bot.recordsReply(ctx, message.Chat.ID, "calendar", "", 0))
		case "/homework":
			return bot.sendReply(ctx, message.Chat.ID, bot.recordsReply(ctx, message.Chat.ID, "homework", "", 0))
		}
	}
	input := strings.TrimSpace(strings.TrimSpace(message.Text)[len(parts[0]):])
	return bot.sendReply(ctx, message.Chat.ID, bot.command(ctx, message.Chat.ID, update.ID, command, input))
}

func (bot *Bot) answerCallback(ctx context.Context, id, message string) error {
	return bot.telegramRequest(ctx, bot.client, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": message}, nil)
}

func (bot *Bot) sendReply(ctx context.Context, chatID int64, response botReply) error {
	parts := telegramTextParts(response.text)
	for i, part := range parts {
		payload := map[string]any{
			"chat_id": chatID, "text": part, "protect_content": !response.shareable,
			"link_preview_options": map[string]bool{"is_disabled": true},
		}
		if len(response.buttons) > 0 && i == len(parts)-1 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": response.buttons}
		}
		if err := bot.telegramRequest(ctx, bot.client, "sendMessage", payload, nil); err != nil {
			return err
		}
	}
	return nil
}

func telegramTextParts(text string) []string {
	// Use half of Telegram's 4096-character limit so surrogate pairs also fit.
	const maxCharacters = 2000
	var parts []string
	var part []rune
	for line := range strings.SplitSeq(text, "\n") {
		if len(part) > 0 {
			part = append(part, '\n')
		}
		part = append(part, []rune(line)...)
		for len(part) > maxCharacters {
			parts = append(parts, string(part[:maxCharacters]))
			part = part[maxCharacters:]
		}
	}
	if len(part) > 0 {
		parts = append(parts, string(part))
	}
	return parts
}

func (bot *Bot) telegramRequest(ctx context.Context, client *http.Client, method string, payload, output any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("could not encode the Telegram request")
	}
	endpoint := botEndpoint(bot.token, method)
	if bot.learning != nil {
		endpoint = bot.learning.client.endpoint(method)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create the Telegram request")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request) // #nosec G704 -- Origin is the fixed Telegram host or a configured development emulator. Redirects are disabled.
	if err != nil {
		return errors.New("could not send the Telegram request")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusNotFound:
		return errors.New("check the configured Telegram bot token")
	case http.StatusConflict:
		return errors.New("update polling conflict (409), check for a webhook or another consumer using this bot token")
	case http.StatusTooManyRequests:
		var rate struct {
			Parameters struct {
				RetryAfter int64 `json:"retry_after"`
			} `json:"parameters"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&rate)
		return &BotAPIError{Status: http.StatusTooManyRequests, RetryAfter: max(
			telegramRetryHeader(response.Header.Get("Retry-After")), telegramRetrySeconds(rate.Parameters.RetryAfter),
		)}
	case http.StatusOK:
	default:
		return errors.New("request was rejected by Telegram")
	}
	var result struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil || !result.OK {
		return errors.New("request was not acknowledged by Telegram")
	}
	if output != nil && json.Unmarshal(result.Result, output) != nil {
		return errors.New("could not read the Telegram response")
	}
	return nil
}
