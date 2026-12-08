package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
	"tutor-platform/services/core/internal/vk"
)

func TestLearningVKLinkIsolationPostgres(t *testing.T) {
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
	fresh := func() string {
		t.Helper()
		token, err := platform.RandomToken(32)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	_, owner := fixtureTutor(t, st, strings.ToLower(fresh())+"@example.test", "Владелец", "password123")
	_, neighbor := fixtureTutor(t, st, strings.ToLower(fresh())+"@example.test", "Другой преподаватель", "password123")

	const origin = "https://repet.example.test"
	const vkBase = "/api/v1/me/vk"
	const telegramBase = "/api/v1/me/telegram"
	vkSecret, telegramSecret, legacySecret := fresh(), fresh(), fresh()
	cfg := config.Config{
		RequestBodyLimitByte:       1 << 20,
		AppPublicURL:               origin,
		CORSAllowedOrigins:         []string{origin},
		TelegramBridgeSecret:       legacySecret,
		TelegramBridgeChatID:       42,
		TutorApplicationOwnerEmail: "fixture@example.test",
		LearningTelegram:           config.LearningTelegramConfig{Username: "RepetLearningTestBot", LinkSecret: telegramSecret},
		LearningVK:                 config.LearningVKConfig{GroupID: 42, LinkSecret: vkSecret},
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
	call := func(method, path, bearer string, cookie *http.Cookie, body string, status int, output any) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
			r.Header.Set("Origin", origin)
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		if path == vk.LearningLinkEndpoint || path == telegram.LearningLinkEndpoint {
			botHandler.ServeHTTP(res, r)
		} else {
			handler.ServeHTTP(res, r)
		}
		if res.Code != status {
			t.Fatalf("%s %s: got status %d, want %d", method, path, res.Code, status)
		}
		if output != nil && json.Unmarshal(res.Body.Bytes(), output) != nil {
			t.Fatalf("%s %s: invalid response JSON", method, path)
		}
		return res
	}
	type linkResponse struct {
		store.LearningNotificationState
		StartURL string `json:"start_url"`
	}
	var vkLink, telegramLink linkResponse
	call(http.MethodGet, vkBase, "", nil, "", http.StatusUnauthorized, nil)
	call(http.MethodPost, telegramBase+"/link", "", owner, "", http.StatusCreated, &telegramLink)
	res := call(http.MethodPost, vkBase+"/link", "", owner, "", http.StatusCreated, &vkLink)
	vkStart, err := url.Parse(vkLink.StartURL)
	if err != nil || vkStart.Scheme != "https" || vkStart.Host != "vk.me" || vkStart.Path != "/club42" ||
		!vkLink.Enabled || vkLink.Request == nil || vkLink.Request.Status != "pending" ||
		res.Header().Get("Cache-Control") != "no-store" || bytes.Contains(res.Body.Bytes(), []byte(`"link_code"`)) {
		t.Fatal("invalid VK link")
	}
	vkCode := vkStart.Query().Get("ref")
	if !vk.ValidLearningLinkCode(vkCode) || vkStart.Query().Get("ref_source") != "repet" {
		t.Fatal("VK link omitted referral parameters")
	}
	telegramStart, err := url.Parse(telegramLink.StartURL)
	if err != nil || telegramLink.Request == nil {
		t.Fatal("unexpected Telegram link response")
	}
	telegramCode := telegramStart.Query().Get("start")
	res = call(http.MethodGet, vkBase, "", owner, "", http.StatusOK, nil)
	if bytes.Contains(res.Body.Bytes(), []byte(vkCode)) || bytes.Contains(res.Body.Bytes(), []byte(`"link_code"`)) ||
		bytes.Contains(res.Body.Bytes(), []byte(`"start_url"`)) {
		t.Fatal("GET exposed the VK credential")
	}
	var storedHash string
	if err := pool.QueryRow(ctx, "select code_hash from learning_vk_link_requests where id=$1", vkLink.Request.ID).Scan(&storedHash); err != nil ||
		storedHash != platform.TokenHash(vkCode) {
		t.Fatal("VK link code was not stored as a hash")
	}
	var chatID int64
	if err := pool.QueryRow(ctx, "select 10000+(random()*1000000000)::bigint").Scan(&chatID); err != nil {
		t.Fatal(err)
	}
	redeem := func(path, secret, code string, peerID int64, status int) {
		t.Helper()
		body, err := json.Marshal(vk.LearningLinkRedemption{Code: code, UserID: chatID, ChatID: peerID})
		if err != nil {
			t.Fatal(err)
		}
		call(http.MethodPost, path, secret, nil, string(body), status, nil)
	}
	redeem(vk.LearningLinkEndpoint, telegramSecret, vkCode, chatID, http.StatusUnauthorized)
	redeem(vk.LearningLinkEndpoint, legacySecret, vkCode, chatID, http.StatusUnauthorized)
	redeem(telegram.LearningLinkEndpoint, legacySecret, telegramCode, chatID, http.StatusUnauthorized)
	redeem(telegram.LearningLinkEndpoint, vkSecret, telegramCode, chatID, http.StatusUnauthorized)
	for _, endpoint := range []struct{ path, secret string }{{vk.LearningLinkEndpoint, vkSecret}, {telegram.LearningLinkEndpoint, telegramSecret}} {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, endpoint.path, strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+endpoint.secret)
		public := httptest.NewRecorder()
		handler.ServeHTTP(public, r)
		if public.Code != http.StatusNotFound {
			t.Fatalf("bot route is visible on the public listener: %d", public.Code)
		}
	}
	redeem(vk.LearningLinkEndpoint, vkSecret, vkCode, chatID+1, http.StatusBadRequest)
	redeem(vk.LearningLinkEndpoint, vkSecret, telegramCode, chatID, http.StatusNotFound)
	redeem(telegram.LearningLinkEndpoint, telegramSecret, vkCode, chatID, http.StatusNotFound)
	redeem(vk.LearningLinkEndpoint, vkSecret, vkCode, chatID, http.StatusOK)
	redeem(telegram.LearningLinkEndpoint, telegramSecret, telegramCode, chatID, http.StatusOK)
	var vkState, telegramState store.LearningNotificationState
	call(http.MethodGet, vkBase, "", owner, "", http.StatusOK, &vkState)
	if vkState.Connection != nil || vkState.Request == nil || vkState.Request.DisplayName != "ВК ID "+strconv.FormatInt(chatID, 10) {
		t.Fatal("reservation must show a VK identity hint before granting delivery")
	}
	confirm := func(base, id string) string { return base + "/link/" + id + "/confirm" }
	call(http.MethodPost, confirm(vkBase, telegramLink.Request.ID), "", owner, "", http.StatusNotFound, nil)
	call(http.MethodPost, confirm(vkBase, vkLink.Request.ID), "", neighbor, "", http.StatusNotFound, nil)
	call(http.MethodPost, confirm(vkBase, vkLink.Request.ID), "", owner, "", http.StatusOK, &vkState)
	call(http.MethodPost, confirm(telegramBase, telegramLink.Request.ID), "", owner, "", http.StatusOK, &telegramState)
	if vkState.Connection == nil || !vkState.Connection.Available || vkState.Request != nil ||
		telegramState.Connection == nil || !telegramState.Connection.Available || telegramState.Request != nil {
		t.Fatal("the account should support both providers independently")
	}
	call(http.MethodPut, vkBase+"/preferences", "", owner, `{"assignments":false,"reviews":true,"lessons":false}`, http.StatusOK, nil)
	call(http.MethodDelete, vkBase, "", owner, "", http.StatusOK, &vkState)
	call(http.MethodGet, telegramBase, "", owner, "", http.StatusOK, &telegramState)
	if vkState.Connection != nil || vkState.Preferences.Assignments || vkState.Preferences.Lessons ||
		telegramState.Connection == nil || !telegramState.Preferences.Assignments || !telegramState.Preferences.Lessons {
		t.Fatal("VK settings or unlink affected Telegram")
	}
	// An existing VK chat can follow a new referral after disconnecting.
	redeem(vk.LearningLinkEndpoint, vkSecret, vkCode, chatID, http.StatusNotFound)
	var relink linkResponse
	call(http.MethodPost, vkBase+"/link", "", owner, "", http.StatusCreated, &relink)
	relinkURL, err := url.Parse(relink.StartURL)
	if err != nil || relink.Request == nil {
		t.Fatal("could not create a new VK referral")
	}
	newCode := relinkURL.Query().Get("ref")
	if newCode == vkCode || !vk.ValidLearningLinkCode(newCode) {
		t.Fatal("reconnecting needs a new referral parameter")
	}
	redeem(vk.LearningLinkEndpoint, vkSecret, newCode, chatID, http.StatusOK)
	call(http.MethodPost, confirm(vkBase, relink.Request.ID), "", owner, "", http.StatusOK, &vkState)
	if vkState.Connection == nil || !vkState.Connection.Available || vkState.Preferences.Assignments || vkState.Preferences.Lessons {
		t.Fatal("reconnecting VK should preserve its notification preferences")
	}
	for _, credential := range []string{vkSecret, telegramSecret, vkCode, telegramCode, newCode} {
		if strings.Contains(logs.String(), credential) {
			t.Fatal("request logs exposed a notification credential")
		}
	}
}
