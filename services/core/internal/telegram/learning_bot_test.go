package telegram

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type learningSendPayload struct {
	ChatID         int64  `json:"chat_id"`
	Text           string `json:"text"`
	ProtectContent bool   `json:"protect_content"`
	ReplyMarkup    struct {
		Keyboard [][]botButton `json:"inline_keyboard"`
	} `json:"reply_markup"`
}

func TestLearningBotCheckConnection(t *testing.T) {
	const token = "12345:fixture_token_until_testing_only"
	const secret = "synthetic_secret_for_testing_only"
	const username = "RepetLearningFixtureBot"
	const matchingUser = `{"ok":true,"result":{"is_bot":true,"username":"RepetLearningFixtureBot"}}`
	const noWebhook = `{"ok":true,"result":{"url":""}}`
	for _, tc := range []struct {
		name, user, webhook, wantError string
	}{
		{"configured", matchingUser, noWebhook, ""},
		{"alias", `{"ok":true,"result":{"is_bot":true,"username":"AnotherBot","active_usernames":["repetlearningfixturebot"]}}`, noWebhook, ""},
		{"wrong bot", `{"ok":true,"result":{"is_bot":true,"username":"AnotherBot"}}`, "", "LEARNING_TELEGRAM_BOT_USERNAME"},
		{"active webhook", matchingUser, `{"ok":true,"result":{"url":"https://repet.example.test/private-hook"}}`, "active webhook"},
		{"invalid token", `{"ok":false,"error_code":401,"description":"bot credential ` + token + `"}`, "", "status 401"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/bot"+token+"/getMe":
					_, _ = io.WriteString(w, tc.user)
				case r.Method == http.MethodPost && r.URL.Path == "/bot"+token+"/getWebhookInfo" && tc.webhook != "":
					_, _ = io.WriteString(w, tc.webhook)
				default:
					t.Error("unexpected Bot API call while checking configuration")
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer api.Close()
			bot, err := NewLearningBot("http://bot-api:8082", "https://repet.example.test", username, secret,
				NewLearningBotClient(token, api.URL, nil), nil)
			if err != nil {
				t.Fatal(err)
			}
			err = bot.CheckConnection(t.Context())
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), token) ||
				strings.Contains(err.Error(), "private-hook") {
				t.Fatal("the check should report the configuration problem without credentials or URL")
			}
		})
	}
}

func TestLearningBotRateLimitAndHTTPSButton(t *testing.T) {
	token := "12345:fixture_token_until_testing_only"
	target := "https://repet.example.test/assignments?assignment=sample"
	requests := make(chan learningSendPayload, 2)
	responses := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+token+"/sendMessage" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body learningSendPayload
		_ = json.NewDecoder(r.Body).Decode(&body)
		requests <- body
		if response := <-responses; response != "" {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, response)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":42}}`)
	}))
	defer server.Close()
	client := NewLearningBotClient(token, server.URL, server.Client())

	responses <- `{"ok":false,"error_code":429,"description":"sensitive upstream body","parameters":{"retry_after":7}}`
	err := client.Send(t.Context(), 4455, "Работа проверена.", "Посмотреть результат", target)
	var apiErr *BotAPIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusTooManyRequests || apiErr.RetryAfter != 7*time.Second ||
		strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("Telegram rate-limit response was not represented safely")
	}
	responses <- ""
	if err := client.Send(t.Context(), 4455, "Работа проверена.", "Посмотреть результат", target); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		payload := <-requests
		keyboard := payload.ReplyMarkup.Keyboard
		if payload.ChatID != 4455 || !payload.ProtectContent || len(keyboard) != 1 || len(keyboard[0]) != 1 ||
			keyboard[0][0].URL != target || keyboard[0][0].Text != "Посмотреть результат" {
			t.Fatal("notification markup was not delivered as a protected HTTPS link")
		}
	}
	err = client.Send(t.Context(), 4455, "Работа проверена.", "Посмотреть результат", "http://repet.example.test")
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		t.Fatal("non-HTTPS notification button was accepted")
	}
}

func TestLearningBotPrivateStartAndHelp(t *testing.T) {
	const token = "12345:fixture_token_until_testing_only"
	const secret = "synthetic_secret_for_testing_only"
	const username = "RepetLearningFixtureBot"
	const settingsURL = "https://repet.example.test/settings?channel=telegram#telegram"
	code := strings.Repeat("z", 43)
	reservations := make(chan LearningLinkRedemption, 8)
	responses := make(chan learningSendPayload, 8)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != LearningLinkEndpoint || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input LearningLinkRedemption
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reservations <- input
		switch input.ChatID {
		case 101:
			_, _ = io.WriteString(w, `{"status":"reserved"}`)
		case 102:
			w.WriteHeader(http.StatusConflict)
		case 103:
			_, _ = io.WriteString(w, `{"status":"linked"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer site.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+token+"/sendMessage" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body learningSendPayload
		_ = json.NewDecoder(r.Body).Decode(&body)
		responses <- body
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":42}}`)
	}))
	defer api.Close()
	bot, err := NewLearningBot(site.URL, "https://repet.example.test", username, secret, NewLearningBotClient(token, api.URL, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, kind, command, answer, url string
		chatID, userID                   int64
		reserve                          bool
	}{
		{"start", "private", "/start " + code, "подтвердите", settingsURL, 101, 101, true},
		{"expired", "private", "/start " + code, "истекла", settingsURL, 102, 102, true},
		{"linked", "private", "/start " + code, "уже подключён", settingsURL, 103, 103, true},
		{"stolen", "private", "/start " + code, "недоступна", settingsURL, 104, 104, true},
		{"empty", "private", "/start", "выбрать уведомления", settingsURL, 101, 101, false},
		{"help", "private", "/help", "выбрать уведомления", settingsURL, 101, 101, false},
		{"malformed", "private", "/start invalid", "недействительна", settingsURL, 101, 101, false},
		{"group", "supergroup", "/start@" + username + " " + code, "в личном чате", "https://t.me/" + username, -601, 101, false},
		{"mismatch", "private", "/start " + code, "", "", 102, 101, false},
		{"other_bot", "supergroup", "/start@AnotherBot " + code, "", "", -601, 101, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Marshal wire JSON to cover the actual update decoding.
			wire, _ := json.Marshal(map[string]any{"update_id": 81, "message": map[string]any{
				"chat": map[string]any{"id": tc.chatID, "type": tc.kind},
				"from": map[string]any{"id": tc.userID, "first_name": "QA", "last_name": "User", "username": "test_user"},
				"text": tc.command,
			}})
			var update learningBotUpdate
			if json.Unmarshal(wire, &update) != nil {
				t.Fatal("fixture could not decode a Telegram message")
			}
			if err := bot.handleUpdate(t.Context(), update); err != nil {
				t.Fatal(err)
			}
			select {
			case redeemed := <-reservations:
				if !tc.reserve || redeemed.ChatID != tc.chatID || redeemed.UserID != tc.userID || redeemed.Code != code ||
					redeemed.DisplayName != "QA User (@test_user)" {
					t.Fatal("unexpected internal redemption")
				}
			default:
				if tc.reserve {
					t.Fatal("expected internal redemption")
				}
			}
			select {
			case reply := <-responses:
				keyboard := reply.ReplyMarkup.Keyboard
				if tc.answer == "" || reply.ChatID != tc.chatID || !strings.Contains(reply.Text, tc.answer) ||
					strings.Contains(reply.Text, code) || len(keyboard) != 1 || len(keyboard[0]) != 1 || keyboard[0][0].URL != tc.url {
					t.Fatal("unexpected Telegram response")
				}
			default:
				if tc.answer != "" {
					t.Fatal("expected Telegram response")
				}
			}
		})
	}
}
