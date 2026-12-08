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
		if !strings.Contains(body.Text, "Новая заявка") {
			t.Fatal("application notification missing")
		}
		for _, private := range []string{application.Name, application.Contact, "Подготовка к ОГЭ", application.Grade, application.Note} {
			if strings.Contains(body.Text, private) {
				t.Fatalf("private application data reached Telegram: %q", private)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	if err := NewApplicationSender(token, chatID, "https://repet.example.test", false, transport).Send(context.Background(), application); err != nil {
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
		err := NewApplicationSender(token, chatID, "https://repet.example.test", false, transport).Send(context.Background(), application)
		if err == nil || strings.Contains(err.Error(), token) {
			t.Fatal("unacknowledged notification was accepted or its token was exposed")
		}
	}
}

func TestInteractiveApplicationSenderUsesSharedApplicationID(t *testing.T) {
	const id = "ec2856da-46c6-4f22-87f9-8a405438b1ca"
	transport := testTransport(func(request *http.Request) (*http.Response, error) {
		var body struct {
			ReplyMarkup struct {
				Keyboard [][]map[string]string `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		buttons := body.ReplyMarkup.Keyboard
		if len(buttons) != 2 || len(buttons[0]) != 2 || len(buttons[1]) != 1 {
			t.Fatalf("unexpected application buttons: %#v", buttons)
		}
		if buttons[0][0]["callback_data"] != "app:"+id+":contacted" || buttons[0][1]["callback_data"] != "app:"+id+":booked" {
			t.Fatal("buttons must refer to the same stored application")
		}
		if buttons[1][0]["url"] != "https://repet.example.test/dashboard#tutor-applications" {
			t.Fatal("the site button did not open the inbox")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	sender := NewApplicationSender("12345:synthetic-token", 123456, "https://repet.example.test/", true, transport)
	if err := sender.Send(context.Background(), domain.TutorApplication{ID: id}); err != nil {
		t.Fatal(err)
	}
}
