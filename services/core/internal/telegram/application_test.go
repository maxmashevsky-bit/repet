package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"tutor-platform/services/core/internal/domain"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestApplicationSender(t *testing.T) {
	const token = "12345:synthetic-token"
	const chatID = 123456
	application := domain.TutorApplication{
		TutorApplicationFields: domain.TutorApplicationFields{
			Name: "Ученик", Contact: "student@example.test", Goal: "oge", Grade: "9 класс", Note: "Личный комментарий",
		},
	}
	transport := testTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Scheme != "https" || request.URL.Host != "api.telegram.org" || request.URL.Path != "/bot"+token+"/sendMessage" {
			t.Fatal("unexpected Telegram request destination")
		}
		var body struct {
			ChatID             int64  `json:"chat_id"`
			Text               string `json:"text"`
			ProtectContent     bool   `json:"protect_content"`
			ParseMode          string `json:"parse_mode"`
			LinkPreviewOptions struct {
				Disabled bool `json:"is_disabled"`
			} `json:"link_preview_options"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.ChatID != chatID || !body.ProtectContent || !body.LinkPreviewOptions.Disabled || body.ParseMode != "" {
			t.Fatal("unexpected Telegram message settings")
		}
		for _, expected := range []string{application.Name, application.Contact, "Подготовка к ОГЭ", application.Grade} {
			if !strings.Contains(body.Text, expected) {
				t.Fatalf("Telegram text is missing %q", expected)
			}
		}
		if strings.Contains(body.Text, application.Note) {
			t.Fatal("private application note reached Telegram")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	if err := NewApplicationSender(token, chatID, transport).Send(context.Background(), application); err != nil {
		t.Fatal(err)
	}

	for _, transport := range []testTransport{
		func(*http.Request) (*http.Response, error) { return nil, errors.New("transport failed for " + token) },
		func(request *http.Request) (*http.Response, error) {
			if request.URL.Host != "api.telegram.org" {
				t.Fatal("Telegram redirect was followed")
			}
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://elsewhere.test/"}}, Body: http.NoBody}, nil
		},
		func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":false}`))}, nil
		},
	} {
		err := NewApplicationSender(token, chatID, transport).Send(context.Background(), application)
		if err == nil || strings.Contains(err.Error(), token) {
			t.Fatal("unacknowledged notification was accepted or its token was exposed")
		}
	}
}
