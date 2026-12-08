package telegram

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"tutor-platform/services/core/internal/domain"
)

func TestBotConfirmsReceiptFromPrivateChat(t *testing.T) {
	const guardianChat = 65432
	const relationID = "00000000-0000-4000-8000-000000000001"
	const draftID = "00000000-0000-4000-8000-000000000002"
	const paymentID = "00000000-0000-4000-8000-000000000003"
	const fileID = "telegram-fixture-image"
	const filePath = "documents/file_1.png"
	var draft domain.TelegramReceiptDraft
	type protectedMessage struct {
		ChatID         int64  `json:"chat_id"`
		Text           string `json:"text"`
		ProtectContent bool   `json:"protect_content"`
		ReplyMarkup    struct {
			Keyboard [][]botButton `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	var replies []protectedMessage
	var downloads, submits int
	bot := newTestBot(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "127.0.0.1:9999" {
			out := map[string]any{"ok": true}
			switch r.URL.Path {
			case "/bot" + testBotToken + "/answerCallbackQuery":
				return botTestResponse(t, 400, map[string]any{"ok": false}), nil
			case "/bot" + testBotToken + "/sendMessage":
				var message protectedMessage
				readBotRequest(t, r, &message)
				replies = append(replies, message)
			case "/bot" + testBotToken + "/getFile":
				var input map[string]string
				readBotRequest(t, r, &input)
				if input["file_id"] != fileID {
					t.Fatalf("unexpected file ID: %v", input)
				}
				out["result"] = map[string]any{"file_path": filePath, "file_size": 8}
			case "/file/bot" + testBotToken + "/" + filePath:
				downloads++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test PNG"))}, nil
			default:
				t.Fatal("unexpected request to Telegram fixture")
			}
			return botTestResponse(t, 200, out), nil
		}
		if r.URL.Host != "bot-api:8082" || r.Header.Get("Authorization") != "Bearer "+testBotSecret ||
			r.Header.Get("X-Telegram-Private-Chat-Id") != "65432" {
			t.Fatal("invalid receipt bridge request")
		}
		switch r.URL.Path {
		case BridgeEndpoint + "/portal/menu":
			return botTestResponse(t, 404, nil), nil
		case BridgeEndpoint + "/portal/receipt-targets":
			return botTestResponse(t, 200, domain.TelegramReceiptTargets{Items: []domain.TelegramReceiptTarget{
				{RelationID: relationID, StudentName: "Ученик", TutorName: "Репетитор"},
			}}), nil
		case BridgeEndpoint + "/portal/receipt":
			var action domain.TelegramReceiptAction
			readBotRequest(t, r, &action)
			switch action.Action {
			case "select":
				if action.RelationID != relationID {
					t.Fatal("wrong relation")
				}
				draft = domain.TelegramReceiptDraft{ID: draftID, Price: 150050, RelationID: relationID, StudentName: "Ученик", TutorName: "Репетитор"}
			case "status", "review":
				if draft.ID == "" {
					return botTestResponse(t, 404, nil), nil
				}
			case "quantity":
				draft.Lessons = action.Lessons
			case "attach":
				draft.FileID, draft.Filename = action.FileID, action.Filename
			case "submit":
				if action.DraftID != draftID || action.FileID != fileID || draft.Filename != "receipt.png" || !bytes.Equal(action.Receipt, []byte("test PNG")) {
					t.Fatal("receipt was not downloaded and submitted for the confirmed draft")
				}
				submits++
				draft.PaymentID, draft.FileID = paymentID, ""
			default:
				t.Fatalf("unexpected action %q", action.Action)
			}
			return botTestResponse(t, 200, draft), nil
		}
		t.Fatal("unexpected bot API request")
		return nil, nil
	})
	if err := bot.EnableLearningNotifications("RepetFixtureBot", "synthetic-learning-link-secret-1234", "http://127.0.0.1:9999"); err != nil {
		t.Fatal(err)
	}
	chat := botChat{ID: guardianChat, Type: "private"}
	user := botUser{ID: guardianChat}
	update := func(u botUpdate) {
		t.Helper()
		if err := bot.handleUpdate(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	sendText := func(text string) { update(botUpdate{Message: &botMessage{Chat: chat, From: user, Text: text}}) }
	press := func(data string) {
		update(botUpdate{Callback: &botCallback{ID: "fixture", Data: data, From: user, Message: &botMessage{Chat: chat}}})
	}
	sendText("/start")
	if len(replies[0].ReplyMarkup.Keyboard) < 3 || replies[0].ReplyMarkup.Keyboard[2][0].Data != "menu:tutor" {
		t.Fatal("unlinked user did not receive the role choices")
	}
	press("menu:tutor")
	if !strings.Contains(replies[1].ReplyMarkup.Keyboard[0][0].URL, "intent=tutor") {
		t.Fatal("tutor onboarding did not point to the cabinet")
	}
	sendText("/receipt")
	press("r:select:" + relationID)
	sendText("2")
	update(botUpdate{Message: &botMessage{Chat: chat, From: user, Document: &botReceiptFile{ID: fileID, Size: 8, MIMEType: "image/png"}}})
	confirmation := replies[len(replies)-1].Text
	if !strings.Contains(confirmation, "3001,00 ₽") || !strings.Contains(confirmation, "Ученик: Ученик") ||
		!strings.Contains(confirmation, "Преподаватель: Репетитор") || downloads != 0 || submits != 0 {
		t.Fatal("receipt was sent before confirmation or the total was wrong")
	}
	chat.Type = "group"
	press("r:send:" + draftID)
	chat.Type = "private"
	press("r:send:" + draftID)
	press("r:send:" + draftID)
	if downloads != 1 || submits != 1 || !strings.Contains(replies[len(replies)-1].Text, "на проверку") {
		t.Fatal("replay or group callback affected the receipt")
	}
	for _, reply := range replies {
		if reply.ChatID != guardianChat || !reply.ProtectContent {
			t.Fatal("receipt flow used the wrong chat or unprotected messages")
		}
	}
}

func TestPortalButtonsForAdditionalReceiptTargetsAndAccessConfirmation(t *testing.T) {
	const firstRelation = "ebf4d4e5-a284-432e-b8cb-d351ba6733d0"
	const nextRelation = "ba08f22b-1d81-46c5-bc68-c3374ab8826d"
	const draftID = "5dc488e7-fe4b-4ed1-acb0-2c2b1efa5646"
	draft := domain.TelegramReceiptDraft{ID: draftID, RelationID: firstRelation, Price: 150000}
	bot := newTestBot(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case BridgeEndpoint + "/portal/menu":
			return botTestResponse(t, 200, domain.TelegramMenu{Tutor: true}), nil
		case BridgeEndpoint + "/portal/receipt-targets":
			if r.URL.Query().Get("offset") == "8" {
				return botTestResponse(t, 200, domain.TelegramReceiptTargets{Items: []domain.TelegramReceiptTarget{
					{RelationID: nextRelation, StudentName: "Следующий ученик", TutorName: "Преподаватель"},
				}}), nil
			}
			next := 8
			return botTestResponse(t, 200, domain.TelegramReceiptTargets{Items: []domain.TelegramReceiptTarget{
				{RelationID: firstRelation, StudentName: "Ученик", TutorName: "Преподаватель"},
			}, NextOffset: &next}), nil
		case BridgeEndpoint + "/portal/receipt":
			var action domain.TelegramReceiptAction
			readBotRequest(t, r, &action)
			switch {
			case action.Action == "select" && action.RelationID == nextRelation:
				return botTestResponse(t, 409, nil), nil
			case action.Action == "select" && action.RelationID == firstRelation, action.Action == "status" && draft.StudentName != "":
				draft.StudentName, draft.TutorName = "Ученик", "Преподаватель"
				return botTestResponse(t, 200, draft), nil
			default:
				return botTestResponse(t, 404, nil), nil
			}
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
			return nil, nil
		}
	})
	if err := bot.EnableLearningNotifications("RepetFixtureBot", "synthetic-learning-link-secret-1234", ""); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	press := func(reply botReply, label string) botReply {
		t.Helper()
		for _, row := range reply.buttons {
			for _, item := range row {
				if item.Text == label {
					return bot.portalCallback(ctx, testOwnerChat, item.Data)
				}
			}
		}
		t.Fatalf("missing button %q in %+v", label, reply.buttons)
		return botReply{}
	}
	needsApproval := press(bot.portalMenu(ctx, testOwnerChat), "Подтвердить доступ преподавателя")
	if !strings.Contains(needsApproval.buttons[0][0].URL, "intent=tutor") {
		t.Fatal("approval button did not open tutor settings")
	}
	targets := bot.receiptTargets(ctx, testOwnerChat, 0)
	selectOther := press(targets, "Следующие")
	active := press(targets, "Ученик · Преподаватель")
	conflict := press(selectOther, "Следующий ученик · Преподаватель")
	resumed := press(conflict, "Открыть текущий чек")
	if active.text != resumed.text || !strings.Contains(resumed.text, "1500,00 ₽") {
		t.Fatal("reopening the current receipt changed the selected student or price")
	}
}
