package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const (
	testBotToken  = "12345:00000000000000000000"
	testBotSecret = "synthetic-telegram-bridge-secret"
	testOwnerChat = 123456
)

func newTestBot(t *testing.T, transport testTransport) *Bot {
	t.Helper()
	bot, err := NewBot("http://bot-api:8082", "https://repet.example.test", testBotSecret, testBotToken, testOwnerChat, transport)
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func botTestResponse(t *testing.T, status int, payload any) *http.Response {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(data)))}
}

func readBotRequest(t *testing.T, request *http.Request, output any) {
	t.Helper()
	if err := json.NewDecoder(request.Body).Decode(output); err != nil {
		t.Fatal(err)
	}
}

func TestBotPollsLearningLinksAndLinkedTutorCommandsTogether(t *testing.T) {
	const visitor, linkedTutor = 54321, 54322
	const secret = "synthetic-learning-link-secret-1234"
	const username = "Maxim_Math_bot"
	const settings = "https://repet.example.test/settings?channel=telegram#telegram"
	code := strings.Repeat("z", 43)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var polls, reserved, ownerReads int
	var replies []learningSendPayload
	bot := newTestBot(t, func(request *http.Request) (*http.Response, error) {
		if request.URL.Host == "127.0.0.1:9999" {
			switch request.URL.Path {
			case "/bot" + testBotToken + "/getUpdates":
				polls++
				var query struct{ Offset int64 }
				readBotRequest(t, request, &query)
				if polls == 1 && query.Offset == 0 {
					return botTestResponse(t, http.StatusOK, map[string]any{"ok": true, "result": []botUpdate{
						{ID: 81, Message: &botMessage{Chat: botChat{ID: visitor, Type: "private"}, From: botUser{ID: visitor, FirstName: "Ира", Username: "fixture"}, Text: "/start@" + username + " " + code}},
						{ID: 82, Message: &botMessage{Chat: botChat{ID: testOwnerChat, Type: "private"}, From: botUser{ID: testOwnerChat}, Text: "/students"}},
						{ID: 83, Message: &botMessage{Chat: botChat{ID: visitor, Type: "private"}, From: botUser{ID: visitor}, Text: "/students"}},
						{ID: 84, Message: &botMessage{Chat: botChat{ID: -4, Type: "group"}, From: botUser{ID: visitor}, Text: "/start " + code}},
						{ID: 85, Message: &botMessage{Chat: botChat{ID: linkedTutor, Type: "private"}, From: botUser{ID: linkedTutor}, Text: "/students"}},
						{ID: 86, Message: &botMessage{Chat: botChat{ID: linkedTutor, Type: "private"}, From: botUser{ID: linkedTutor}, Text: "/menu"}},
					}}), nil
				}
				if polls != 2 || query.Offset != 87 {
					t.Fatalf("unexpected poll %d at offset %d", polls, query.Offset)
				}
				cancel()
				return botTestResponse(t, http.StatusOK, map[string]any{"ok": true, "result": []botUpdate{}}), nil
			case "/bot" + testBotToken + "/sendMessage":
				var reply learningSendPayload
				readBotRequest(t, request, &reply)
				replies = append(replies, reply)
				return botTestResponse(t, http.StatusOK, map[string]bool{"ok": true}), nil
			}
		}
		if request.URL.Host == "bot-api:8082" {
			switch request.URL.Path {
			case LearningLinkEndpoint:
				reserved++
				var body LearningLinkRedemption
				readBotRequest(t, request, &body)
				if body.Code != code || body.UserID != visitor || body.ChatID != visitor || body.DisplayName != "Ира (@fixture)" ||
					request.Header.Get("Authorization") != "Bearer "+secret {
					t.Fatal("bad learning link redemption")
				}
				return botTestResponse(t, http.StatusOK, map[string]string{"status": "reserved"}), nil
			case BridgeEndpoint + "/students":
				if request.Header.Get("Authorization") != "Bearer "+testBotSecret {
					t.Fatal("command lost its service credential")
				}
				switch request.Header.Get("X-Telegram-Private-Chat-Id") {
				case "123456":
					ownerReads++
					return botTestResponse(t, http.StatusOK, domain.TutorRosterPage{}), nil
				case "54321":
					return botTestResponse(t, http.StatusForbidden, nil), nil
				case "54322":
					return botTestResponse(t, http.StatusOK, domain.TutorRosterPage{
						Students: []domain.TutorRosterStudent{{Name: "Ученик другого преподавателя"}},
					}), nil
				}
			case BridgeEndpoint + "/planner":
				return botTestResponse(t, http.StatusOK, domain.TutorPlan{}), nil
			case BridgeEndpoint + "/portal/menu":
				return botTestResponse(t, http.StatusOK, domain.TelegramMenu{Tutor: true, TutorReady: true}), nil
			}
		}
		t.Fatalf("unexpected request to %s", request.URL.Host)
		return nil, nil
	})
	if err := bot.EnableLearningNotifications(username, secret, "http://127.0.0.1:9999"); err != nil {
		t.Fatal(err)
	}
	bot.Run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if reserved != 1 || ownerReads != 1 || len(replies) != 5 {
		t.Fatalf("got %d redemptions, %d owner reads and %d replies", reserved, ownerReads, len(replies))
	}
	keyboard := replies[0].ReplyMarkup.Keyboard
	if !strings.Contains(replies[0].Text, "подтвердите") || strings.Contains(replies[0].Text, code) ||
		len(keyboard) != 2 || len(keyboard[0]) != 1 || keyboard[0][0].URL != settings ||
		len(keyboard[1]) != 1 || keyboard[1][0].Text != "Открыть меню" {
		t.Fatal("bad reply to the learning link")
	}
	if !strings.Contains(replies[3].Text, "Ученик другого преподавателя") ||
		!slices.ContainsFunc(replies[4].ReplyMarkup.Keyboard, func(row []botButton) bool {
			return slices.ContainsFunc(row, func(button botButton) bool { return button.Data == "menu:commands" })
		}) {
		t.Fatal("linked tutor did not get their roster and tutor commands")
	}
}

func TestBotStudentChangesReadAndWriteSharedSitePlan(t *testing.T) {
	const name = "Добавлен в Telegram"
	var card domain.PlanStudent
	var writes int
	bot := newTestBot(t, func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "bot-api:8082" ||
			request.Header.Get("Authorization") != "Bearer "+testBotSecret ||
			request.Header.Get("X-Telegram-Private-Chat-Id") != "123456" {
			t.Fatal("bridge request has unexpected destination or credentials")
		}
		switch request.Method + " " + request.URL.RequestURI() {
		case "POST " + BridgeEndpoint + "/planner/students":
			var payload struct {
				Name      string `json:"name"`
				RequestID string `json:"request_id"`
			}
			readBotRequest(t, request, &payload)
			if !platform.ValidUUID(payload.RequestID) || payload.Name != name {
				t.Fatalf("unexpected student write: %#v", payload)
			}
			writes++
			if writes == 1 {
				card = domain.PlanStudent{ID: payload.RequestID, Name: payload.Name}
				return nil, errors.New("response lost after the site saved the student")
			}
			if payload.RequestID != card.ID {
				t.Fatal("bot retried the Telegram update with a fresh request ID")
			}
			return botTestResponse(t, http.StatusCreated, card), nil
		case "GET " + BridgeEndpoint + "/students?offset=0":
			return botTestResponse(t, http.StatusOK, domain.TutorRosterPage{
				Students: []domain.TutorRosterStudent{{Name: "Приглашение принято на сайте"}},
			}), nil
		case "GET " + BridgeEndpoint + "/planner":
			return botTestResponse(t, http.StatusOK, domain.TutorPlan{
				Students: []domain.PlanStudent{card, {Name: "Добавлен на сайте"}},
			}), nil
		default:
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL.Path)
			return nil, nil
		}
	})
	ctx := context.Background()
	for range 2 {
		if reply := bot.command(ctx, testOwnerChat, 42, "/addstudent", name); !strings.Contains(reply.text, "Карточка сохранена") {
			t.Fatal(reply.text)
		}
	}
	if writes != 3 {
		t.Fatalf("got %d student writes, expected one retry and one replay", writes)
	}
	reply := bot.command(ctx, testOwnerChat, 43, "/students", "")
	for _, value := range []string{name, "Добавлен на сайте", "Приглашение принято на сайте"} {
		if !strings.Contains(reply.text, value) {
			t.Fatalf("student missing from Telegram: %s", value)
		}
	}
	if reply.shareable {
		t.Fatal("student list can be forwarded")
	}
}

func TestBotApplicationAndCallbackUseSharedSiteRecord(t *testing.T) {
	const applicationID = "ec2856da-46c6-4f22-87f9-8a405438b1ca"
	const visitorChat = 987654
	var application domain.TutorApplication
	var replyText string
	var responses, patches int
	bot := newTestBot(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "api.telegram.org":
			if request.Header.Get("Authorization") != "" {
				t.Fatal("site credentials reached Telegram")
			}
			var payload struct {
				Text           string `json:"text"`
				ProtectContent bool   `json:"protect_content"`
			}
			readBotRequest(t, request, &payload)
			if request.URL.Path == "/bot"+testBotToken+"/sendMessage" && !payload.ProtectContent {
				t.Fatal("private application response can be forwarded")
			}
			responses++
			replyText = payload.Text
			return botTestResponse(t, http.StatusOK, map[string]bool{"ok": true}), nil
		case "bot-api:8082":
			if request.Header.Get("Authorization") != "Bearer "+testBotSecret {
				t.Fatal("bridge credential missing")
			}
		default:
			t.Fatal("unexpected request destination")
		}

		switch request.Method + " " + request.URL.RequestURI() {
		case "POST " + BridgeEndpoint + "/applications":
			if request.Header.Get("X-Telegram-Private-Chat-Id") != "987654" || !platform.ValidUUID(request.Header.Get("Idempotency-Key")) {
				t.Fatal("application must carry the visitor's private chat and a retry key")
			}
			var payload struct {
				domain.TutorApplicationFields
				Consent        bool   `json:"consent"`
				ConsentVersion string `json:"consent_version"`
			}
			readBotRequest(t, request, &payload)
			if !payload.Consent || payload.ConsentVersion != domain.TutorApplicationNoticeVersion || payload.Name != "Ирина" || payload.Contact != "family@example.test" ||
				payload.Goal != "oge" || payload.Grade != "9 класс" || payload.Note != "" {
				t.Fatalf("application did not use the website payload: %#v", payload)
			}
			application = domain.TutorApplication{ID: applicationID, Status: "new", TutorApplicationFields: payload.TutorApplicationFields}
			return botTestResponse(t, http.StatusCreated, map[string]string{"status": "sent"}), nil
		case "PATCH " + BridgeEndpoint + "/applications/" + applicationID:
			if request.Header.Get("X-Telegram-Private-Chat-Id") != "123456" || application.ID != applicationID {
				t.Fatal("only the owner can update the existing application")
			}
			var payload struct {
				Status string `json:"status"`
			}
			readBotRequest(t, request, &payload)
			patches++
			application.Status = payload.Status
			return botTestResponse(t, http.StatusOK, application), nil
		case "GET " + BridgeEndpoint + "/applications?offset=0":
			if request.Header.Get("X-Telegram-Private-Chat-Id") != "123456" {
				t.Fatal("only the owner can read the applications")
			}
			return botTestResponse(t, http.StatusOK, domain.TutorApplicationPage{
				Applications: []domain.TutorApplication{application},
			}), nil
		default:
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL.Path)
			return nil, nil
		}
	})
	ctx := context.Background()
	apply := botUpdate{ID: 42, Message: &botMessage{
		Chat: botChat{ID: visitorChat, Type: "private"}, From: botUser{ID: visitorChat},
		Text: "/apply Ирина | family@example.test | ОГЭ | 9 класс | - | согласна " + domain.TutorApplicationNoticeVersion,
	}}
	withoutConsent := *apply.Message
	withoutConsent.Text = strings.ReplaceAll(withoutConsent.Text, "согласна", "позже")
	if err := bot.handleUpdate(ctx, botUpdate{ID: 41, Message: &withoutConsent}); err != nil || application.ID != "" || !strings.Contains(replyText, "/privacy") {
		t.Fatalf("a visitor could apply without consent: %v", err)
	}
	if err := bot.handleUpdate(ctx, apply); err != nil || application.Status != "new" || !strings.Contains(replyText, "Заявка сохранена") {
		t.Fatalf("visitor application failed: %v", err)
	}
	callback := &botCallback{
		ID: "click", Data: "app:" + applicationID + ":booked",
		From: botUser{ID: visitorChat}, Message: &botMessage{Chat: botChat{ID: visitorChat, Type: "private"}},
	}
	if err := bot.handleUpdate(ctx, botUpdate{Callback: callback}); err != nil || patches != 0 || responses != 2 {
		t.Fatalf("visitor callback was handled: %v", err)
	}
	callback.From.ID = testOwnerChat
	callback.Message.Chat = botChat{ID: -1, Type: "group"}
	if err := bot.handleUpdate(ctx, botUpdate{Callback: callback}); err != nil || patches != 0 || responses != 2 {
		t.Fatalf("group callback was handled: %v", err)
	}
	callback.Message.Chat = botChat{ID: testOwnerChat, Type: "private"}
	if err := bot.handleUpdate(ctx, botUpdate{Callback: callback}); err != nil || patches != 1 || application.Status != "booked" {
		t.Fatalf("owner callback did not update the application: %v", err)
	}
	reply := bot.command(ctx, testOwnerChat, 45, "/applications", "")
	if !strings.Contains(reply.text, "Ирина · Записан") {
		t.Fatalf("bot did not read the saved status: %s", reply.text)
	}
}

func TestBotInviteReturnsForwardableSiteLink(t *testing.T) {
	const invitePath = "/invite/00000000000000000000000000000000"
	var link = invitePath
	bot := newTestBot(t, func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Path != BridgeEndpoint+"/invitations" ||
			!platform.ValidUUID(request.Header.Get("Idempotency-Key")) {
			t.Fatal("invitation did not use the idempotent site route")
		}
		var body map[string]string
		readBotRequest(t, request, &body)
		if body["student_email"] != "student@example.test" || body["student_name"] != "Имя ученика" {
			t.Fatalf("unexpected invitation body: %#v", body)
		}
		return botTestResponse(t, http.StatusCreated, map[string]string{"accept_url": link}), nil
	})
	ctx := context.Background()
	reply := bot.command(ctx, testOwnerChat, 46, "/invite", "student@example.test | Имя ученика")
	if !reply.shareable || !strings.Contains(reply.text, "https://repet.example.test"+invitePath) {
		t.Fatalf("the invitation link cannot be forwarded: %#v", reply)
	}
	link = "https://other.example.test" + invitePath
	reply = bot.command(ctx, testOwnerChat, 47, "/invite", "student@example.test | Имя ученика")
	if reply.shareable || strings.Contains(reply.text, link) {
		t.Fatalf("the bot returned an unexpected URL: %#v", reply)
	}
}

func TestBotPollingConflictErrorOmitsCredentials(t *testing.T) {
	bot := newTestBot(t, func(request *http.Request) (*http.Response, error) {
		return botTestResponse(t, http.StatusConflict, map[string]string{"description": testBotToken}), nil
	})
	err := bot.telegramRequest(context.Background(), bot.pollClient, "getUpdates", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "webhook") || strings.Contains(err.Error(), testBotToken) {
		t.Fatalf("unexpected Telegram polling error: %v", err)
	}
}
