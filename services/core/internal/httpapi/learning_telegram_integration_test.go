package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
)

func TestLearningTelegramLinkPostgres(t *testing.T) {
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
	newAccount := func() (domain.User, *http.Cookie) {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		user, session, err := st.RegisterUser(ctx, id+"@example.test", "Synthetic account", "test-password-123", domain.RoleStudent, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return user, &http.Cookie{Name: store.SessionCookieName, Value: session}
	}
	account, cookie := newAccount()
	_, secondCookie := newAccount()
	secret, err := platform.RandomToken(32)
	if err != nil {
		t.Fatal(err)
	}
	const siteOrigin = "https://repet.example.test"
	const base = "/api/v1/me/telegram"
	cfg := config.Config{
		RequestBodyLimitByte: 1 << 20,
		AppPublicURL:         siteOrigin,
		CORSAllowedOrigins:   []string{siteOrigin},
		LearningTelegram:     config.LearningTelegramConfig{Username: "RepetLearningTestBot", LinkSecret: secret},
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
	request := func(method, path, bearer string, session *http.Cookie, input []byte) *httptest.ResponseRecorder {
		var body io.Reader
		if input != nil {
			body = bytes.NewReader(input)
		}
		r := httptest.NewRequestWithContext(ctx, method, path, body)
		if input != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if session != nil {
			r.AddCookie(session)
			r.Header.Set("Origin", siteOrigin)
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		if path == telegram.LearningLinkEndpoint {
			botHandler.ServeHTTP(response, r)
		} else {
			handler.ServeHTTP(response, r)
		}
		return response
	}
	call := func(method, path string, session *http.Cookie, body []byte, want int, output any) *httptest.ResponseRecorder {
		t.Helper()
		res := request(method, path, "", session, body)
		if res.Code != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, res.Code, want)
		}
		if output != nil {
			if err := json.Unmarshal(res.Body.Bytes(), output); err != nil {
				t.Fatalf("%s %s: invalid response JSON", method, path)
			}
		}
		return res
	}
	create := func(session *http.Cookie) (string, string) {
		t.Helper()
		var reply struct {
			store.LearningTelegramState
			StartURL string `json:"start_url"`
		}
		res := call(http.MethodPost, base+"/link", session, nil, http.StatusCreated, &reply)
		u, err := url.Parse(reply.StartURL)
		if err != nil || u.Scheme != "https" || u.Host != "t.me" || u.Path != "/RepetLearningTestBot" ||
			!telegram.ValidLearningLinkCode(u.Query().Get("start")) || !reply.Enabled || reply.Request == nil ||
			reply.Request.Status != "pending" || time.Until(reply.Request.ExpiresAt) < 9*time.Minute ||
			time.Until(reply.Request.ExpiresAt) > 10*time.Minute+5*time.Second || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("invalid Telegram link or TTL")
		}
		return reply.Request.ID, u.Query().Get("start")
	}
	redeem := func(code string, userID, chatID int64, bearer string) *httptest.ResponseRecorder {
		data, _ := json.Marshal(telegram.LearningLinkRedemption{
			Code: code, UserID: userID, ChatID: chatID, DisplayName: "  QA\u202e\nTelegram  ",
		})
		return request(http.MethodPost, telegram.LearningLinkEndpoint, bearer, nil, data)
	}
	checkCode := func(r *httptest.ResponseRecorder, want string) {
		t.Helper()
		var reply struct{ Error AppError }
		if json.Unmarshal(r.Body.Bytes(), &reply) != nil || reply.Error.Code != want {
			t.Fatalf("expected error code %s (status %d)", want, r.Code)
		}
	}

	call(http.MethodGet, base, nil, nil, http.StatusUnauthorized, nil)
	call(http.MethodPut, base+"/preferences", cookie, []byte(`{"assignments":false}`), http.StatusBadRequest, nil)
	call(http.MethodPut, base+"/preferences", cookie, []byte(`{"assignments":true,"reviews":true,"lessons":true,"account_id":"forged"}`), http.StatusBadRequest, nil)
	var state store.LearningTelegramState
	call(http.MethodGet, base, cookie, nil, http.StatusOK, &state)
	if !state.Enabled || !state.Preferences.Assignments || !state.Preferences.Reviews || !state.Preferences.Lessons {
		t.Fatal("unexpected Telegram defaults")
	}

	id, code := create(cookie)
	status := call(http.MethodGet, base, cookie, nil, http.StatusOK, nil)
	if bytes.Contains(status.Body.Bytes(), []byte(code)) || bytes.Contains(status.Body.Bytes(), []byte("start_url")) {
		t.Fatal("GET exposed the one-time credential")
	}
	var storedHash string
	if err := pool.QueryRow(ctx, "select code_hash from learning_telegram_link_requests where id=$1", id).Scan(&storedHash); err != nil ||
		storedHash != platform.TokenHash(code) {
		t.Fatal("link code was not stored as a hash")
	}
	confirmPath := func(id string) string { return base + "/link/" + id + "/confirm" }
	call(http.MethodPost, confirmPath(id), cookie, nil, http.StatusUnprocessableEntity, nil)

	// Derive unique, positive Telegram IDs so repeated runs use new per-chat buckets.
	var firstChat int64
	if err := pool.QueryRow(ctx, "select 10000+(random()*1000000000)::bigint").Scan(&firstChat); err != nil {
		t.Fatal(err)
	}
	if res := redeem(code, firstChat, firstChat, "invalid"); res.Code != http.StatusUnauthorized {
		t.Fatalf("internal endpoint accepted invalid credentials: %d", res.Code)
	}
	if res := redeem(code, firstChat, -firstChat, secret); res.Code != http.StatusBadRequest {
		t.Fatalf("internal endpoint accepted a group: %d", res.Code)
	}
	if res := redeem(code, firstChat, firstChat+10, secret); res.Code != http.StatusBadRequest {
		t.Fatalf("internal endpoint accepted a chat/user mismatch: %d", res.Code)
	}
	type raceResult struct {
		chat   int64
		status int
	}
	start := make(chan struct{})
	results := make(chan raceResult, 2)
	for _, competing := range []int64{firstChat, firstChat + 1} {
		go func(id int64) {
			<-start
			results <- raceResult{id, redeem(code, id, id, secret).Code}
		}(competing)
	}
	close(start)
	one, two := <-results, <-results
	if two.status == http.StatusOK {
		one, two = two, one
	}
	if one.status != http.StatusOK || two.status != http.StatusNotFound {
		t.Fatalf("two-chat reservation got %d and %d", one.status, two.status)
	}
	chatID := one.chat
	if res := redeem(code, chatID, chatID, secret); res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte("reserved")) {
		t.Fatalf("same-chat reservation replay got %d", res.Code)
	}
	call(http.MethodGet, base, cookie, nil, http.StatusOK, &state)
	if state.Connection != nil || state.Request == nil || state.Request.Status != "reserved" || state.Request.DisplayName != "QA Telegram" {
		t.Fatal("reserved identity should be a confirmation hint only")
	}
	call(http.MethodPost, confirmPath(id), secondCookie, nil, http.StatusNotFound, nil)
	call(http.MethodDelete, base+"/link/"+id, secondCookie, nil, http.StatusNotFound, nil)
	res := call(http.MethodPost, confirmPath(id), cookie, nil, http.StatusOK, &state)
	if state.Connection == nil || !state.Connection.Available || state.Request != nil || bytes.Contains(res.Body.Bytes(), []byte("display_name")) {
		t.Fatal("confirmation did not establish the connection privately")
	}
	call(http.MethodPost, confirmPath(id), cookie, nil, http.StatusOK, &state)
	if res := redeem(code, chatID, chatID, secret); res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte("linked")) {
		t.Fatalf("same-chat consumed replay got %d", res.Code)
	}

	secondID, secondCode := create(secondCookie)
	if res := redeem(secondCode, chatID, chatID, secret); res.Code != http.StatusOK {
		t.Fatalf("same chat could not reserve another account's request: %d", res.Code)
	}
	checkCode(call(http.MethodPost, confirmPath(secondID), secondCookie, nil, http.StatusConflict, nil), "telegram_account_conflict")

	cancelID, cancelCode := create(cookie)
	call(http.MethodDelete, base+"/link/"+cancelID, cookie, nil, http.StatusOK, &state)
	if state.Request != nil || redeem(cancelCode, chatID, chatID, secret).Code != http.StatusNotFound {
		t.Fatal("cancelled link remained usable")
	}
	firstConnectedAt := state.Connection.ConnectedAt
	if _, err := pool.Exec(ctx, "update learning_telegram_connections set unavailable_at=clock_timestamp() where account_id=$1", account.ID); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, base, cookie, nil, http.StatusOK, &state)
	if state.Connection == nil || state.Connection.Available {
		t.Fatal("unavailable channel was shown as active")
	}
	reconnectID, reconnectCode := create(cookie)
	if res := redeem(reconnectCode, chatID, chatID, secret); res.Code != http.StatusOK {
		t.Fatalf("reconnect reservation got %d", res.Code)
	}
	call(http.MethodPost, confirmPath(reconnectID), cookie, nil, http.StatusOK, &state)
	if state.Connection == nil || !state.Connection.Available || !state.Connection.ConnectedAt.After(firstConnectedAt) {
		t.Fatal("same-chat reconnect did not restore availability")
	}

	expiringID, expiringCode := create(cookie)
	if res := redeem(expiringCode, chatID, chatID, secret); res.Code != http.StatusOK {
		t.Fatalf("expiry test reservation got %d", res.Code)
	}
	if _, err := pool.Exec(ctx, "update learning_telegram_link_requests set expires_at=clock_timestamp()-interval '1 second' where id=$1", expiringID); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, base, cookie, nil, http.StatusOK, &state)
	if state.Request == nil || state.Request.Status != "expired" || state.Request.DisplayName != "" {
		t.Fatal("status did not hide an expired confirmation hint")
	}
	checkCode(call(http.MethodPost, confirmPath(expiringID), cookie, nil, http.StatusConflict, nil), "telegram_link_expired")
	res = redeem(expiringCode, chatID, chatID, secret)
	if res.Code != http.StatusConflict {
		t.Fatalf("expired code was accepted: %d", res.Code)
	}
	checkCode(res, "telegram_link_expired")

	_, replacedCode := create(cookie)
	res = call(http.MethodPost, base+"/link", cookie, nil, http.StatusTooManyRequests, nil)
	if res.Header().Get("Retry-After") == "" || redeem(expiringCode, chatID, chatID, secret).Code != http.StatusNotFound {
		t.Fatal("creation limit or replacement cancellation did not apply")
	}
	call(http.MethodPut, base+"/preferences", cookie, []byte(`{"assignments":false,"reviews":true,"lessons":false}`), http.StatusOK, &state)
	call(http.MethodDelete, base, cookie, nil, http.StatusOK, &state)
	if state.Connection != nil || state.Request != nil || state.Preferences.Assignments || !state.Preferences.Reviews || state.Preferences.Lessons {
		t.Fatal("unlink did not remove account authorization or preserve preferences")
	}
	if redeem(replacedCode, chatID, chatID, secret).Code != http.StatusNotFound {
		t.Fatal("unlink left a pending code usable")
	}
	call(http.MethodPost, confirmPath(secondID), secondCookie, nil, http.StatusOK, nil)
	for range 12 {
		if r := redeem(code, chatID+50, chatID+50, secret); r.Code != http.StatusNotFound {
			t.Fatalf("unexpected response before redemption rate limit: %d", r.Code)
		}
	}
	if r := redeem(code, chatID+50, chatID+50, secret); r.Code != http.StatusTooManyRequests || r.Header().Get("Retry-After") == "" {
		t.Fatalf("redemption rate limit did not apply: %d", r.Code)
	}

	cfg.LearningTelegram = config.LearningTelegramConfig{}
	handler = NewServer(cfg, slog.New(slog.NewTextHandler(&logs, nil)), st, auth.DevProvider{})
	call(http.MethodGet, base, secondCookie, nil, http.StatusOK, &state)
	if state.Enabled || state.Connection == nil {
		t.Fatal("paused delivery hid the existing connection")
	}
	call(http.MethodPost, base+"/link", secondCookie, nil, http.StatusNotFound, nil)
	call(http.MethodDelete, base, secondCookie, nil, http.StatusOK, &state)
	if state.Enabled || state.Connection != nil {
		t.Fatal("pausing delivery prevented account unlinking")
	}
	for _, private := range []string{code, secondCode, cancelCode, reconnectCode, expiringCode, replacedCode, secret, cookie.Value, secondCookie.Value} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("request logs exposed a Telegram or session credential")
		}
	}
}
