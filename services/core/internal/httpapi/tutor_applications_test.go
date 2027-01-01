package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

type applicationTestLimit struct {
	retry   time.Duration
	calls   int
	scope   string
	subject string
}

func (*applicationTestLimit) ConsumeAuthLimit(context.Context, string, string, int, time.Duration) (time.Duration, error) {
	panic("expected a single transaction for both application limits")
}

func (l *applicationTestLimit) ConsumeAuthLimits(_ context.Context, limits []store.AuthLimit) (time.Duration, error) {
	l.calls++
	if len(limits) != 2 || limits[0].Scope != l.scope || limits[1].Scope != "tutor-application:global" ||
		l.subject != "" && limits[0].Subject != l.subject {
		panic("missing application rate limits")
	}
	return l.retry, nil
}

func TestTutorApplicationDelivery(t *testing.T) {
	const origin = "http://localhost:3000"
	const valid = `{"name":"Мария","contact":"+7 (999) 123-45-67","goal":"oge","grade":"9","note":"Пробела в геометрии", "consent":true,"consent_version":"` + domain.TutorApplicationNoticeVersion + ".smtp" + `"}`
	addr, messages := testSMTP(t)
	cfg := config.Config{
		CORSAllowedOrigins: []string{origin}, RequestBodyLimitByte: 1 << 20,
		SMTPAddr: addr, SMTPFrom: "no-reply@example.test", TutorApplicationEmail: "tutor@example.test",
	}
	limits := &applicationTestLimit{scope: "tutor-application:ip"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := newServerWithTracer(cfg, logger, nil, nil, limits, nil)
	post := func(handler http.Handler, requestOrigin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tutor-applications", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", requestOrigin)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	for _, tc := range []struct {
		name, origin, body string
		status             int
	}{
		{"missing origin", "", valid, http.StatusForbidden},
		{"foreign origin", "http://elsewhere.test", valid, http.StatusForbidden},
		{"missing consent", origin, strings.Replace(valid, "true", "false", 1), http.StatusBadRequest},
		{"client channel", origin, strings.TrimSuffix(valid, "}") + `,"consent_channel":"telegram"}`, http.StatusBadRequest},
		{"invalid contact", origin, strings.Replace(valid, "+7 (999) 123-45-67", "некорректный контакт", 1), http.StatusBadRequest},
		{"server-owned field", origin, strings.TrimSuffix(valid, "}") + `,"owner_id":"other"}`, http.StatusBadRequest},
		{"oversized request", origin, strings.Repeat(" ", 8<<10) + valid, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := post(handler, tc.origin, tc.body).Code; got != tc.status {
				t.Fatalf("status %d, expected %d", got, tc.status)
			}
		})
	}
	if limits.calls != 0 {
		t.Fatalf("invalid applications used the delivery quota: %d", limits.calls)
	}
	if got := post(handler, origin, strings.Replace(valid, domain.TutorApplicationNoticeVersion+".smtp", "outdated", 1)); got.Code != http.StatusConflict ||
		!strings.Contains(got.Body.String(), "application_notice_changed") {
		t.Fatalf("outdated application reached delivery: %d %s", got.Code, got.Body)
	}
	limits.retry = 15 * time.Second
	if got := post(handler, origin, valid); got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "15" {
		t.Fatalf("unexpected rate limit response: %d %s", got.Code, got.Body)
	}
	limits.retry = 0
	if got := post(handler, origin, valid); got.Code != http.StatusCreated || !strings.Contains(got.Body.String(), `"status":"sent"`) {
		t.Fatalf("unexpected submission response: %d %s", got.Code, got.Body)
	}
	select {
	case message := <-messages:
		for _, part := range []string{"To: tutor@example.test", "Имя: Мария", "Контакт для ответа: +7 (999) 123-45-67", "Цель: Подготовка к ОГЭ"} {
			if !strings.Contains(message, part) {
				t.Fatalf("SMTP message is missing %q", part)
			}
		}
		for _, detail := range []string{"Класс:", "Пробела в геометрии"} {
			if strings.Contains(message, detail) {
				t.Fatalf("SMTP message included %q", detail)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("SMTP did not receive the application")
	}
	select {
	case <-messages:
		t.Fatal("an invalid or limited application reached SMTP")
	default:
	}
	for _, unavailable := range []config.Config{{CORSAllowedOrigins: []string{origin}}, {
		CORSAllowedOrigins: []string{origin}, RequestBodyLimitByte: 1 << 20,
		SMTPFrom: cfg.SMTPFrom, TutorApplicationEmail: cfg.TutorApplicationEmail,
	}} {
		if got := post(newServerWithTracer(unavailable, logger, nil, nil, limits, nil), origin, valid).Code; got != http.StatusServiceUnavailable {
			t.Fatalf("expected unavailable mail to return 503, got %d", got)
		}
	}
}

func TestTelegramApplicationSubmissionRejectsInvalidRequests(t *testing.T) {
	const path = "/api/v1/internal/telegram/applications"
	const body = `{"name":"Мария","contact":"@fixture","goal":"oge","grade":"9","consent":true,"consent_version":"` + domain.TutorApplicationNoticeVersion + `"}`
	const key = "00000000-0000-4000-8000-000000000001"
	const secret = "test-only-machine-credential-not-for-use"
	const origin = "https://example.test"
	cfg := config.Config{
		TelegramBridgeSecret: secret, TelegramBridgeChatID: 421,
		TutorApplicationOwnerEmail: "owner@example.test", RequestBodyLimitByte: 1 << 20,
		CORSAllowedOrigins: []string{origin},
	}
	limit := &applicationTestLimit{scope: "tutor-application:telegram-chat", subject: "42"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, test := range []struct {
		name, header, body string
		values             []string
		status             int
	}{
		{name: "missing credential", header: "Authorization", status: http.StatusUnauthorized},
		{name: "duplicate credential", header: "Authorization", values: []string{"Bearer " + secret, "Bearer " + secret}, status: http.StatusUnauthorized},
		{name: "group chat", header: "X-Telegram-Private-Chat-Id", values: []string{"-42"}, status: http.StatusForbidden},
		{name: "noncanonical chat", header: "X-Telegram-Private-Chat-Id", values: []string{"042"}, status: http.StatusForbidden},
		{name: "duplicate chat", header: "X-Telegram-Private-Chat-Id", values: []string{"42", "42"}, status: http.StatusForbidden},
		{name: "browser origin", header: "Origin", values: []string{origin}, status: http.StatusForbidden},
		{name: "missing event key", header: "Idempotency-Key", status: http.StatusBadRequest},
		{name: "missing consent", body: strings.Replace(body, "true", "false", 1), status: http.StatusBadRequest},
		{name: "owner supplied", body: strings.TrimSuffix(body, "}") + `,"owner_id":"other"}`, status: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := test.body
			if payload == "" {
				payload = body
			}
			request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+secret)
			request.Header.Set("X-Telegram-Private-Chat-Id", "42")
			request.Header.Set("Idempotency-Key", key)
			if test.header != "" {
				request.Header.Del(test.header)
				for _, value := range test.values {
					request.Header.Add(test.header, value)
				}
			}
			response := httptest.NewRecorder()
			newBotInternalServer(cfg, log, nil, limit).ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("HTTP %d, want %d: %s", response.Code, test.status, response.Body)
			}
		})
	}
	if limit.calls != 0 {
		t.Fatalf("the quota was consumed by an invalid request, %d calls", limit.calls)
	}
	cfg.TelegramBridgeSecret = ""
	response := httptest.NewRecorder()
	newBotInternalServer(cfg, log, nil, limit).ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("disabled endpoint returned HTTP %d", response.Code)
	}
}

func TestTelegramApplicationSubmissionSharesInboxAndNotificationPostgres(t *testing.T) {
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

	event, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	webEvent, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	newEvent, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	chatNumber, err := strconv.ParseInt(event[:8], 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	applicantChat := strconv.FormatInt(1000+chatNumber, 10)
	const origin = "https://example.test"
	const body = `{"name":"Мария","contact":"@fixture","goal":"oge","grade":"9","note":"Комментарий только в кабинете","consent":true,"consent_version":"` + domain.TutorApplicationNoticeVersion + `"}`
	st := store.New(pool)
	owner, cookie := fixtureTutor(t, st, event+"@example.test", "Teacher", "password123")
	if _, err := pool.Exec(ctx, "update users set email_verified_at=now() where id=$1", owner.ID); err != nil {
		t.Fatal(err)
	}
	mailAddress, mail := testSMTP(t)
	cfg := config.Config{
		SMTPAddr: mailAddress, SMTPFrom: "fixture@example.test", TutorApplicationEmail: "unused@example.test",
		TelegramBridgeSecret: "test-only-machine-credential-not-for-use", TelegramBridgeChatID: 421,
		TutorApplicationOwnerEmail: owner.Email, TutorApplicationTelegramChatID: 421,
		RequestBodyLimitByte: 1 << 20, CORSAllowedOrigins: []string{origin},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
	const telegramPath = "/api/v1/internal/telegram/applications"
	const websitePath = "/api/v1/tutor-applications"
	noticeResponse := httptest.NewRecorder()
	handler.ServeHTTP(noticeResponse, httptest.NewRequest(http.MethodGet, websitePath+"/notice", nil))
	if noticeResponse.Code != http.StatusOK || noticeResponse.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(noticeResponse.Body.String(), domain.TutorApplicationNoticeVersion+".inbox") ||
		!strings.Contains(noticeResponse.Body.String(), `"mode":"inbox"`) {
		t.Fatalf("invalid public notice: %d %s", noticeResponse.Code, noticeResponse.Body)
	}

	send := func(method, path, payload, chatID string, status int, keys ...string) []byte {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(payload))
		// Isolate each fixture's IP quota while all its retries share one address.
		request.RemoteAddr = "[2001:db8::" + event[:4] + ":" + event[4:8] + "]:1234"
		request.Header.Set("Content-Type", "application/json")
		if chatID != "" {
			request.Header.Set("Authorization", "Bearer "+cfg.TelegramBridgeSecret)
			request.Header.Set("X-Telegram-Private-Chat-Id", chatID)
		} else {
			request.AddCookie(cookie)
			request.Header.Set("Origin", origin)
		}
		if method == http.MethodPost {
			if len(keys) > 0 {
				request.Header.Set("Idempotency-Key", keys[0])
			} else if path == telegramPath {
				request.Header.Set("Idempotency-Key", event)
			} else {
				request.Header.Set("Idempotency-Key", webEvent)
			}
		}
		response := httptest.NewRecorder()
		if chatID != "" {
			botHandler.ServeHTTP(response, request)
		} else {
			handler.ServeHTTP(response, request)
		}
		if response.Code != status {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
		return response.Body.Bytes()
	}
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusCreated)
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusCreated)
	send(http.MethodPost, telegramPath, strings.Replace(body, "Мария", "Ирина", 1), applicantChat, http.StatusConflict)
	webBody := strings.Replace(body, "Мария", "Наталья", 1)
	const webRevision = domain.TutorApplicationNoticeVersion + ".inbox"
	webBody = strings.Replace(webBody, domain.TutorApplicationNoticeVersion, webRevision, 1)
	oldBody := strings.Replace(webBody, webRevision, "synthetic-old-notice", 1)
	if _, err := pool.Exec(ctx, "update users set email_verified_at=null where id=$1", owner.ID); err != nil {
		t.Fatal(err)
	}
	send(http.MethodPost, websitePath, webBody, "", http.StatusServiceUnavailable)
	if _, err := pool.Exec(ctx, "update users set email_verified_at=now() where id=$1", owner.ID); err != nil {
		t.Fatal(err)
	}
	send(http.MethodPost, websitePath, oldBody, "", http.StatusConflict)
	send(http.MethodPost, websitePath, webBody, "", http.StatusCreated)
	var recorded int
	if err := pool.QueryRow(ctx, `select count(*) from tutor_applications
		where recipient_email=$1 and consent_received_at between created_at - interval '1 second' and now()
		and ((submission_key=$3 and consent_channel='telegram' and consent_version=$2) or (submission_key=$4 and consent_channel='web' and consent_version=$5))`,
		owner.Email, domain.TutorApplicationNoticeVersion, event, webEvent, webRevision).Scan(&recorded); err != nil || recorded != 2 {
		t.Fatalf("server-owned consent evidence: count=%d, error=%v", recorded, err)
	}
	var acceptedAt time.Time
	if err := pool.QueryRow(ctx, `update tutor_applications set consent_version='synthetic-old-notice'
		where recipient_email=$1 and submission_key=$2 returning consent_received_at`, owner.Email, webEvent).Scan(&acceptedAt); err != nil {
		t.Fatal(err)
	}
	send(http.MethodPost, websitePath, oldBody, "", http.StatusCreated)
	send(http.MethodPost, websitePath, webBody, "", http.StatusConflict)
	var matched bool
	if err := pool.QueryRow(ctx, `select consent_received_at=$3 and consent_version='synthetic-old-notice'
		from tutor_applications where recipient_email=$1 and submission_key=$2`, owner.Email, webEvent, acceptedAt).Scan(&matched); err != nil || !matched {
		t.Fatalf("consent changed during replay: %v, %v", matched, err)
	}
	// Older rows retain unknown evidence, even when an accepted request is retried.
	if _, err := pool.Exec(ctx, `update tutor_applications set consent_version=null, consent_channel=null, consent_received_at=null
		where recipient_email=$1 and submission_key=$2`, owner.Email, webEvent); err != nil {
		t.Fatal(err)
	}
	oldBody = strings.Replace(webBody, `,"consent_version":"`+webRevision+`"`, "", 1)
	send(http.MethodPost, websitePath, oldBody, "", http.StatusCreated)
	if err := pool.QueryRow(ctx, `select consent_received_at is null and consent_version is null and consent_channel is null
		from tutor_applications where recipient_email=$1 and submission_key=$2`, owner.Email, webEvent).Scan(&matched); err != nil || !matched {
		t.Fatalf("historic consent was backfilled: %v, %v", matched, err)
	}
	send(http.MethodGet, telegramPath, "", applicantChat, http.StatusForbidden)
	send(http.MethodPatch, telegramPath+"/"+event, `{"status":"booked"}`, applicantChat, http.StatusForbidden)

	var website, telegram domain.TutorApplicationPage
	for _, view := range []struct {
		path, chat string
		page       *domain.TutorApplicationPage
	}{{websitePath, "", &website}, {telegramPath, "421", &telegram}} {
		if err := json.Unmarshal(send(http.MethodGet, view.path, "", view.chat, http.StatusOK), view.page); err != nil ||
			len(view.page.Applications) != 2 || view.page.NewCount != 2 {
			t.Fatalf("unexpected inbox at %s: %+v, %v", view.path, view.page, err)
		}
	}
	for i, app := range website.Applications {
		if telegram.Applications[i].ID != app.ID || app.Note == "" || telegram.Applications[i].Note != "" {
			t.Fatal("the views must share the same applications and keep notes on the website")
		}
	}
	for _, restricted := range []struct {
		mode       domain.TelegramApplicationAccess
		listStatus int
	}{
		{domain.TelegramApplicationSignal, http.StatusForbidden},
		{domain.TelegramApplicationRead, http.StatusOK},
	} {
		restrictedConfig := cfg
		restrictedConfig.TelegramApplicationAccess = restricted.mode
		original := botHandler
		botHandler = NewBotInternalServer(restrictedConfig, logger, st)
		response := send(http.MethodGet, telegramPath, "", "421", restricted.listStatus)
		if restricted.mode == domain.TelegramApplicationSignal && strings.Contains(string(response), "@fixture") {
			t.Fatal("signal mode exposed contact details")
		}
		send(http.MethodPatch, telegramPath+"/"+website.Applications[0].ID, `{"status":"booked"}`, "421", http.StatusForbidden)
		botHandler = original
	}
	select {
	case <-mail:
		t.Fatal("the inbox application was also sent by SMTP")
	default:
	}
	var queued int
	if err := pool.QueryRow(ctx, `select count(*) from tutor_applications
		where recipient_email=$1 and telegram_chat_id=421 and telegram_available_at is not null`, owner.Email).Scan(&queued); err != nil || queued != 2 {
		t.Fatalf("expected one queued notification per unique application, got %d: %v", queued, err)
	}

	// Exhaust the Telegram sender's quota with retries, then check that a saved
	// request can still be acknowledged and a new request remains limited.
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusCreated)
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusCreated)
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusCreated)
	send(http.MethodPost, telegramPath, strings.Replace(body, "Мария", "Ирина", 1), applicantChat, http.StatusConflict)
	send(http.MethodPost, telegramPath, body, applicantChat, http.StatusTooManyRequests, newEvent)

	var notifications struct {
		Notifications []domain.Notification `json:"notifications"`
	}
	if err := json.Unmarshal(send(http.MethodGet, "/api/v1/notifications", "", "", http.StatusOK), &notifications); err != nil {
		t.Fatal(err)
	}
	if len(notifications.Notifications) != 2 {
		t.Fatalf("expected one site notification per unique application, got %d", len(notifications.Notifications))
	}
	for _, notification := range notifications.Notifications {
		if notification.Href != "/dashboard#tutor-applications" || notification.Title != "Новая заявка на занятие" ||
			notification.Body != "Откройте список заявок, чтобы посмотреть подробности." || notification.ReadAt != nil {
			t.Fatal("unexpected site notification")
		}
	}

	telegramID := website.Applications[1].ID
	webID := website.Applications[0].ID
	send(http.MethodPatch, telegramPath+"/"+telegramID, `{"status":"contacted"}`, "421", http.StatusOK)
	send(http.MethodPatch, websitePath+"/"+webID, `{"status":"booked"}`, "", http.StatusOK)
	for _, view := range []struct {
		path, chat string
	}{{websitePath, ""}, {telegramPath, "421"}} {
		var page domain.TutorApplicationPage
		if err := json.Unmarshal(send(http.MethodGet, view.path, "", view.chat, http.StatusOK), &page); err != nil {
			t.Fatal(err)
		}
		if page.NewCount != 0 || len(page.Applications) != 2 || page.Applications[0].Status != "booked" || page.Applications[1].Status != "contacted" {
			t.Fatalf("application statuses did not sync at %s: %+v", view.path, page)
		}
	}

	delivered := make(map[string]int)
	for i := 0; i < 3; i++ {
		processed, err := st.ProcessTutorApplicationTelegram(ctx, owner.Email, 421, func(_ context.Context, item domain.TutorApplication) error {
			delivered[item.ID]++
			return nil
		})
		if err != nil || processed != (i < 2) {
			t.Fatalf("outbox iteration %d: processed %t, error %v", i, processed, err)
		}
	}
	if len(delivered) != 2 || delivered[telegramID] != 1 || delivered[webID] != 1 {
		t.Fatalf("one application notification per channel expected, got %v", delivered)
	}
}

func TestApplicationNoticeFollowsDeliveryMode(t *testing.T) {
	const origin = "https://example.test"
	const endpoint = "/api/v1/tutor-applications"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	modes := []string{"inbox", "smtp", "unavailable"}
	handlers := map[string]http.Handler{}
	versions := map[string]string{}
	for _, mode := range modes {
		cfg := config.Config{CORSAllowedOrigins: []string{origin}, RequestBodyLimitByte: 1 << 20}
		switch mode {
		case "inbox":
			cfg.TutorApplicationOwnerEmail = "owner@example.test"
		case "smtp":
			cfg.TutorApplicationEmail = "tutor@example.test"
		}
		h := newServerWithTracer(cfg, logger, nil, nil, &applicationTestLimit{scope: "tutor-application:ip"}, nil)
		handlers[mode] = h
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, endpoint+"/notice", nil))
		var notice struct{ Version, Mode, Href string }
		if err := json.Unmarshal(w.Body.Bytes(), &notice); err != nil || w.Code != 200 || notice.Mode != mode ||
			notice.Href != domain.TutorApplicationNoticePath || w.Header().Get("Cache-Control") != "no-store" ||
			len(notice.Version) == 0 || len(notice.Version) > 64 || notice.Version == domain.TutorApplicationNoticeVersion {
			t.Fatalf("unexpected notice for %s: %s", mode, w.Body)
		}
		versions[mode] = notice.Version
	}
	versions["legacy"] = domain.TutorApplicationNoticeVersion
	for old, version := range versions {
		for _, next := range []string{"inbox", "smtp"} {
			if old == next {
				continue
			}
			t.Run(old+"_to_"+next, func(t *testing.T) {
				body := `{"name":"Тест","contact":"pilot@example.test","goal":"oge","consent":true,"consent_version":"` + version + `"}`
				r := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(body))
				r.Header.Set("Origin", origin)
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				handlers[next].ServeHTTP(w, r)
				if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "application_notice_changed") {
					t.Fatalf("expected a fresh notice, got %d %s", w.Code, w.Body)
				}
			})
		}
	}
}
