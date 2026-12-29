package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
)

func TestTelegramBridgeRejectsUntrustedRequests(t *testing.T) {
	cfg := config.Config{TutorApplicationOwnerEmail: "fixture@example.test", TelegramBridgeChatID: 421, TelegramBridgeSecret: "test-only-machine-credential-not-for-use"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name, auth, chat, origin string
		enabled                  bool
		want                     int
	}{
		{"disabled", "", "", "", false, 404},
		{"no token", "", "421", "", true, 401},
		{"wrong token", "Bearer wrong", "421", "", true, 401},
		{"wrong chat", "Bearer " + cfg.TelegramBridgeSecret, "42", "", true, 403},
		{"group chat", "Bearer " + cfg.TelegramBridgeSecret, "-421", "", true, 403},
		{"no chat", "Bearer " + cfg.TelegramBridgeSecret, "", "", true, 403},
		{"empty origin header", "Bearer " + cfg.TelegramBridgeSecret, "421", "", true, 403},
		{"browser", "Bearer " + cfg.TelegramBridgeSecret, "421", "https://example.test", true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			if !tc.enabled {
				c.TelegramBridgeSecret = ""
			}
			request := httptest.NewRequest(http.MethodGet, telegram.BridgeEndpoint+"/planner", nil)
			request.Header.Set("Authorization", tc.auth)
			request.Header.Set("X-Telegram-Private-Chat-Id", tc.chat)
			if tc.origin != "" || tc.name == "empty origin header" {
				request.Header.Set("Origin", tc.origin)
			}
			response := httptest.NewRecorder()
			NewBotInternalServer(c, logger, nil).ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("got %d, want %d", response.Code, tc.want)
			}
		})
	}
}

func TestTelegramBridgeSharesVerifiedTutorDataPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	owner, cookie := fixtureTutor(t, st, id+"@example.test", "Teacher", "password123")
	cfg := config.Config{
		TelegramBridgeSecret: "test-only-machine-credential-not-for-use", TelegramBridgeChatID: 421,
		TutorApplicationOwnerEmail: owner.Email, RequestBodyLimitByte: 1 << 20,
		CORSAllowedOrigins: []string{"https://example.test"},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
	call := func(bot bool, method, path string, body any, want int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		uri := "/api/v1/" + path
		var target http.Handler = handler
		if bot {
			uri = telegram.BridgeEndpoint + "/" + strings.TrimPrefix(path, "telegram/")
			target = botHandler
		}
		r := httptest.NewRequest(method, uri, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		if bot {
			r.Header.Set("Authorization", "Bearer "+cfg.TelegramBridgeSecret)
			r.Header.Set("X-Telegram-Private-Chat-Id", "421")
		} else {
			r.AddCookie(cookie)
			r.Header.Set("Origin", "https://example.test")
		}
		w := httptest.NewRecorder()
		target.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	call(true, "GET", "telegram/planner", nil, 403)
	if _, err := pool.Exec(ctx, "update users set email_verified_at=now() where id=$1", owner.ID); err != nil {
		t.Fatal(err)
	}
	p := domain.EmptyTutorPlan()
	p.Windows = []domain.PlanWindow{{Weekday: 2, StartMinute: 600}}
	p.Students = []domain.PlanStudent{{ID: "b6701ca0-4589-4455-ab0a-449e06f0bb8f", Name: "Добавлен на сайте", Duration: 60}}
	call(false, "PUT", "tutor-planner", p, 200)
	var botPlan domain.TutorPlan
	if err := json.Unmarshal(call(true, "GET", "telegram/planner", nil, 200), &botPlan); err != nil || len(botPlan.Students) != 1 || botPlan.Students[0].Name != p.Students[0].Name {
		t.Fatal("bot did not read the website change", err)
	}
	call(true, "POST", "telegram/planner/students", map[string]string{"request_id": id, "name": "Добавлен в Telegram"}, 201)
	var webPlan domain.TutorPlan
	if err := json.Unmarshal(call(false, "GET", "tutor-planner", nil, 200), &webPlan); err != nil || webPlan.Revision != 2 || len(webPlan.Students) != 2 || webPlan.Students[1].Name != "Добавлен в Telegram" {
		t.Fatal("website did not read the bot change", err)
	}
	fields := domain.TutorApplicationFields{Name: "Test", Goal: "oge", Contact: "@fixture", Note: "private-web-only"}
	if err := st.CreateTutorApplication(ctx, owner.Email, fields, "", domain.TutorApplicationConsent{Version: domain.TutorApplicationNoticeVersion, Channel: "web"}, 0, false); err != nil {
		t.Fatal(err)
	}
	otherEmail := "other-" + owner.Email
	if err := st.CreateTutorApplication(ctx, otherEmail, fields, "", domain.TutorApplicationConsent{Version: domain.TutorApplicationNoticeVersion, Channel: "web"}, 0, false); err != nil {
		t.Fatal(err)
	}
	var otherID string
	if err := pool.QueryRow(ctx, "select id from tutor_applications where recipient_email=$1", otherEmail).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	call(true, "PATCH", "telegram/applications/"+otherID, map[string]string{"status": "booked"}, 404)
	page := domain.TutorApplicationPage{}
	list := call(true, "GET", "telegram/applications", nil, 200)
	if bytes.Contains(list, []byte(fields.Note)) || bytes.Contains(list, []byte(`"note"`)) || json.Unmarshal(list, &page) != nil || len(page.Applications) != 1 {
		t.Fatal("unexpected application projection")
	}
	app := page.Applications[0].ID
	call(true, "PATCH", "telegram/applications/"+app, map[string]string{"owner_id": owner.ID, "status": "booked"}, 400)
	updated := call(true, "PATCH", "telegram/applications/"+app, map[string]string{"status": "booked"}, 200)
	if bytes.Contains(updated, []byte(fields.Note)) || !bytes.Contains(call(false, "GET", "tutor-applications", nil, 200), []byte(`"status":"booked"`)) {
		t.Fatal("inconsistent bot application update or private note disclosure")
	}
	call(false, "PATCH", "tutor-applications/"+app, map[string]string{"status": "contacted"}, 200)
	if !bytes.Contains(call(true, "GET", "telegram/applications", nil, 200), []byte(`"status":"contacted"`)) {
		t.Fatal("bot did not receive website status change")
	}
	if _, err := pool.Exec(ctx, "update users set role='student' where id=$1", owner.ID); err != nil {
		t.Fatal(err)
	}
	call(true, "GET", "telegram/applications", nil, 403)
}
