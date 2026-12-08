package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

type isolatedAuthLimits struct {
	store  *store.Store
	prefix string
}

func (l isolatedAuthLimits) ConsumeAuthLimit(ctx context.Context, scope, subject string, maximum int, window time.Duration) (time.Duration, error) {
	return l.store.ConsumeAuthLimit(ctx, l.prefix+scope, subject, maximum, window)
}

func (l isolatedAuthLimits) ConsumeAuthLimits(ctx context.Context, limits []store.AuthLimit) (time.Duration, error) {
	copy := append([]store.AuthLimit(nil), limits...)
	for i := range copy {
		copy[i].Scope = l.prefix + copy[i].Scope
	}
	return l.store.ConsumeAuthLimits(ctx, copy)
}

func TestHTTPAuthSecurityPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = store.Migrate(t.Context(), pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	uuid := func() string {
		id, e := platform.NewUUID()
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	smtp, messages := testSMTP(t)
	cfg := config.Config{AppEnv: "development", RequestBodyLimitByte: 1 << 20, AuthRateLimitsEnabled: true, SMTPAddr: smtp, SMTPFrom: "no-reply@example.test", AppPublicURL: "http://example.test"}
	limits := isolatedAuthLimits{store: st, prefix: uuid() + ":"}
	server := httptest.NewServer(newServerWithTracer(cfg, log, st, auth.DevProvider{}, limits, nil))
	defer server.Close()
	post := func(target *httptest.Server, path string, body any, spoof string) (int, string) {
		t.Helper()
		data, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r, e := http.NewRequest(http.MethodPost, target.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("True-Client-IP", spoof)
		r.Header.Set("X-Real-IP", spoof)
		r.Header.Set("X-Forwarded-For", spoof)
		response, e := target.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		io.Copy(io.Discard, response.Body)
		return response.StatusCode, response.Header.Get("Retry-After")
	}
	t.Run("authenticated API quota is shared and atomic", func(t *testing.T) {
		t.Setenv(string(config.RateAPI), "6")
		limited, e := config.Load()
		if e != nil {
			t.Fatal(e)
		}
		limited.RequireEmailVerification = false
		_, token, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "API fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		first := newServerWithTracer(limited, log, st, auth.DevProvider{}, limits, nil)
		second := newServerWithTracer(limited, log, store.New(pool), auth.DevProvider{}, limits, nil)
		var group sync.WaitGroup
		results := make(chan int, 16)
		for i := range cap(results) {
			group.Go(func() {
				req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
				req.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: token})
				w := httptest.NewRecorder()
				handler := first
				if i%2 == 1 {
					handler = second
				}
				handler.ServeHTTP(w, req)
				if w.Code == 429 && (w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "rate_limited")) {
					t.Error("missing rate-limit response contract")
				}
				results <- w.Code
			})
		}
		group.Wait()
		close(results)
		accepted := 0
		for status := range results {
			switch status {
			case 200:
				accepted++
			case 429:
			default:
				t.Fatalf("unexpected response %d", status)
			}
		}
		if accepted != 6 {
			t.Fatalf("accepted %d requests, want 6", accepted)
		}
	})
	t.Run("session read preserves a concurrent profile and role change", func(t *testing.T) {
		ctx := t.Context()
		user, token, err := st.RegisterUser(ctx, uuid()+"@example.test", "Original name", "CorrectPassword123!", domain.RoleTutor, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		request := func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
			r.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: token})
			return r
		}
		newEmail := uuid() + "@example.test"
		s := &Server{cfg: cfg, store: st, log: log, provider: auth.DevProvider{}}
		inFlight := s.authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Commit the newer values after session lookup and before the handler reads its actor.
			_, err := pool.Exec(ctx, `update users set role='student', display_name='Updated name', email=$2 where id=$1`, user.ID, newEmail)
			if err != nil {
				t.Fatal(err)
			}
			s.me(w, r)
		}))
		first := httptest.NewRecorder()
		inFlight.ServeHTTP(first, request())
		if first.Code != http.StatusOK {
			t.Fatalf("in-flight /me: %d", first.Code)
		}
		revoked := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(revoked, request())
		if revoked.Code != http.StatusUnauthorized {
			t.Fatalf("old session after role change returned %d", revoked.Code)
		}
		_, rotated, err := st.LoginUser(ctx, newEmail, "CorrectPassword123!", "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		nextRequest := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		nextRequest.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: rotated})
		next := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(next, nextRequest)
		var got domain.User
		if err := json.Unmarshal(next.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if next.Code != http.StatusOK || got.ID != user.ID || got.Role != domain.RoleStudent || got.DisplayName != "Updated name" || got.Email != newEmail {
			t.Fatalf("next /me returned %d and user %+v", next.Code, got)
		}
	})
	t.Run("sessions are private and revocation preserves the current session", func(t *testing.T) {
		user, current, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "Session fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		otherSession, e := st.CreateSession(t.Context(), user, "another browser", "127.0.0.2")
		if e != nil {
			t.Fatal(e)
		}
		_, outsider, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "Other fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		call := func(authToken, method, path string, code int) []byte {
			t.Helper()
			req := httptest.NewRequest(method, path, nil)
			req.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: authToken})
			w := httptest.NewRecorder()
			server.Config.Handler.ServeHTTP(w, req)
			if w.Code != code {
				t.Fatalf("%s %s HTTP %d want %d: %s", method, path, w.Code, code, w.Body)
			}
			return w.Body.Bytes()
		}
		path := "/api/v1/auth/sessions"
		var page domain.CatalogPage[store.AccountSession]
		raw := call(current, http.MethodGet, path, 200)
		if json.Unmarshal(raw, &page) != nil || page.Total != 2 || len(page.Items) != 2 || !page.Items[0].Current ||
			bytes.Contains(raw, []byte("127.0.0.2")) || bytes.Contains(raw, []byte(otherSession)) {
			t.Fatal("invalid or overbroad session projection")
		}
		call(outsider, http.MethodDelete, path+"/"+page.Items[1].ID, 404)
		call(current, http.MethodDelete, path+"/"+page.Items[0].ID, 404)
		call(current, http.MethodDelete, path+"/others", 200)
		call(otherSession, http.MethodGet, path, 401)
		call(current, http.MethodGet, path, 200)
	})
	t.Run("registration records consent and deletion requests stay in their own account", func(t *testing.T) {
		email := uuid() + "@example.test"
		body, err := json.Marshal(map[string]any{"email": email, "display_name": "Privacy fixture", "password": "CorrectPassword123!", "accept_terms": true})
		if err != nil {
			t.Fatal(err)
		}
		register := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
		register.RemoteAddr = "192.0.2.20:12345"
		register.Header.Set("Content-Type", "application/json")
		registered := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(registered, register)
		if registered.Code != 201 || len(registered.Result().Cookies()) != 1 {
			t.Fatalf("registration failed: %d", registered.Code)
		}
		own := registered.Result().Cookies()[0]
		_, token, err := st.RegisterUser(t.Context(), uuid()+"@example.test", "Another privacy fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		foreign := &http.Cookie{Name: store.SessionCookieName, Value: token}
		call := func(cookie *http.Cookie, method, path, body string, status int) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(method, "/api/v1/account/"+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(cookie)
			w := httptest.NewRecorder()
			server.Config.Handler.ServeHTTP(w, req)
			if w.Code != status {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
			}
			return w
		}
		profile := call(own, http.MethodGet, "export-profile", "", 200)
		if !strings.Contains(profile.Body.String(), email) || !strings.Contains(profile.Body.String(), `"terms_version":"2026-11-29"`) || profile.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("consent or private export headers missing")
		}
		call(own, http.MethodPost, "deletion-request", `{"confirm":true,"owner_id":"another"}`, 400)
		first := call(own, http.MethodPost, "deletion-request", `{"confirm":true}`, 200)
		repeat := call(own, http.MethodPost, "deletion-request", `{"confirm":true}`, 200)
		if first.Body.String() != repeat.Body.String() || !strings.Contains(call(foreign, http.MethodGet, "deletion-request", "", 200).Body.String(), `"requested_at":null`) {
			t.Fatal("deletion requests were duplicated or shared")
		}
	})
	t.Run("login failures slow the same account across IPs and API instances", func(t *testing.T) {
		user, _, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "Login fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 5; i++ {
			code, _ := post(server, "/api/v1/auth/login", map[string]string{"email": " " + strings.ToUpper(user.Email) + " ", "password": "wrong"}, "198.51.100.1")
			if code != 401 {
				t.Fatalf("attempt %d: %d", i, code)
			}
		}
		other := httptest.NewServer(newServerWithTracer(cfg, log, store.New(pool), auth.DevProvider{}, limits, nil))
		defer other.Close()
		code, retry := post(other, "/api/v1/auth/login", map[string]string{"email": user.Email, "password": "CorrectPassword123!"}, "203.0.113.55")
		if code != 429 || retry == "" {
			t.Fatalf("recreated server did not retain limit: %d retry=%q", code, retry)
		}
		body, e := json.Marshal(map[string]string{"email": user.Email, "password": "CorrectPassword123!"})
		if e != nil {
			t.Fatal(e)
		}
		requestFromOtherIP := func(want int) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = "192.0.2.19:12345"
			response := httptest.NewRecorder()
			other.Config.Handler.ServeHTTP(response, req)
			if response.Code != want {
				t.Fatalf("login on another IP returned %d, want %d", response.Code, want)
			}
			return response
		}
		requestFromOtherIP(http.StatusTooManyRequests)
		subjectHash := platform.TokenHash(user.Email)
		endCooldown := func() {
			t.Helper()
			if _, e = pool.Exec(t.Context(), `update auth_login_attempts set available_at=clock_timestamp()-interval '1 second' where subject_hash=$1`, subjectHash); e != nil {
				t.Fatal(e)
			}
		}
		endCooldown()
		if code, _ := post(other, "/api/v1/auth/login", map[string]string{"email": user.Email, "password": "wrong"}, "203.0.113.55"); code != 401 {
			t.Fatal("failed password after cooldown", code)
		}
		if got := requestFromOtherIP(http.StatusTooManyRequests).Header().Get("Retry-After"); got != "2" {
			t.Fatalf("cooldown did not grow to two seconds: %q", got)
		}
		endCooldown()
		if code, _ = post(other, "/api/v1/auth/login", map[string]string{"email": user.Email, "password": "CorrectPassword123!"}, "203.0.113.55"); code != 200 {
			t.Fatal("login after expiry", code)
		}
		var ip string
		if e = pool.QueryRow(t.Context(), `select ip_address from sessions where user_id=$1 order by created_at desc limit 1`, user.ID).Scan(&ip); e != nil || ip != "127.0.0.1" {
			t.Fatal("spoofed session IP", ip, e)
		}
		requestFromOtherIP(http.StatusOK)
	})
	t.Run("forgot cooldown sends one local email and does not enumerate unknown accounts", func(t *testing.T) {
		user, _, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "Reset fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 3; i++ {
			if code, _ := post(server, "/api/v1/auth/forgot-password", map[string]string{"email": user.Email}, "203.0.113.1"); code != 200 {
				t.Fatal(code)
			}
		}
		if claimed, err := processAuthEmail(t.Context(), cfg, store.New(pool), store.PasswordResetMail); err != nil || !claimed {
			t.Fatalf("reset job: claimed=%t err=%v", claimed, err)
		}
		select {
		case <-messages:
		default:
			t.Fatal("missing local reset mail")
		}
		select {
		case <-messages:
			t.Fatal("cooldown sent another mail")
		default:
		}
		if code, _ := post(server, "/api/v1/auth/forgot-password", map[string]string{"email": user.Email}, "203.0.113.1"); code != 429 {
			t.Fatal("account mail quota", code)
		}
		unknown := uuid() + "@example.test"
		for i := 0; i < 3; i++ {
			if code, _ := post(server, "/api/v1/auth/forgot-password", map[string]string{"email": unknown}, "203.0.113.1"); code != 200 {
				t.Fatal("unknown account response", code)
			}
		}
		if code, _ := post(server, "/api/v1/auth/forgot-password", map[string]string{"email": unknown}, "203.0.113.1"); code != 429 {
			t.Fatal("unknown quota differs", code)
		}
		if claimed, err := processAuthEmail(t.Context(), cfg, st, store.PasswordResetMail); err != nil || !claimed {
			t.Fatalf("unknown address job: claimed=%t err=%v", claimed, err)
		}
		select {
		case <-messages:
			t.Fatal("unknown address received a reset code")
		default:
		}
	})
	t.Run("unknown reset tokens and repeated requests are bounded", func(t *testing.T) {
		body := map[string]string{"token": strings.Repeat("q", 43), "password": "NewPassword123!"}
		for i := 0; i < 5; i++ {
			if code, _ := post(server, "/api/v1/auth/reset-password", body, "203.0.113.1"); code != 422 {
				t.Fatal(code)
			}
		}
		if code, _ := post(server, "/api/v1/auth/reset-password", body, "203.0.113.2"); code != 429 {
			t.Fatal("token throttle", code)
		}
	})
	t.Run("SMTP failure preserves a previously delivered reset code", func(t *testing.T) {
		user, _, e := st.RegisterUser(t.Context(), uuid()+"@example.test", "Delivery fixture", "CorrectPassword123!", domain.RoleStudent, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		first, _, e := st.IssuePasswordReset(t.Context(), user.Email)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = pool.Exec(t.Context(), `update password_reset_tokens set created_at=clock_timestamp()-interval '61 seconds' where user_id=$1`, user.ID); e != nil {
			t.Fatal(e)
		}
		bad := cfg
		bad.SMTPAddr = "127.0.0.1:invalid"
		target := httptest.NewServer(newServerWithTracer(bad, log, st, auth.DevProvider{}, limits, nil))
		defer target.Close()
		if code, _ := post(target, "/api/v1/auth/forgot-password", map[string]string{"email": user.Email}, "203.0.113.1"); code != 200 {
			t.Fatal("SMTP error disclosed account existence", code)
		}
		if claimed, err := processAuthEmail(t.Context(), bad, st, store.PasswordResetMail); err == nil || !claimed {
			t.Fatalf("failed SMTP job: claimed=%t err=%v", claimed, err)
		}
		if e = st.ResetPassword(t.Context(), first, "NewPassword123!"); e != nil {
			t.Fatal("failed delivery invalidated old code", e)
		}
	})
	t.Run("IP registration quota ignores forged forwarding headers", func(t *testing.T) {
		sharedAttempts := func() int {
			var n int
			if e := pool.QueryRow(t.Context(), `select coalesce((select attempts from auth_rate_limits where scope=$1 and subject_hash=$2),0)`, limits.prefix+"register:global", platform.TokenHash("server")).Scan(&n); e != nil {
				t.Fatal(e)
			}
			return n
		}
		maximum := cfg.RateLimit(config.RateRegisterIP)
		for i := 0; i < maximum; i++ {
			if _, e := limits.ConsumeAuthLimit(t.Context(), "register:ip", "127.0.0.1", maximum, time.Hour); e != nil {
				t.Fatal(e)
			}
		}
		email := uuid() + "@example.test"
		body := map[string]any{"display_name": "Quota fixture", "email": email, "password": "CorrectPassword123!", "accept_terms": true}
		before := sharedAttempts()
		if code, retry := post(server, "/api/v1/auth/register", body, "203.0.113.99"); code != 429 || retry == "" {
			t.Fatal("forged IP bypassed quota", code)
		}
		if sharedAttempts() > before {
			t.Fatal("blocked IP consumed another client's shared work budget")
		}
		var count int
		if e := pool.QueryRow(t.Context(), `select count(*) from users where email=$1`, email).Scan(&count); e != nil || count != 0 {
			t.Fatal("rate-limited registration wrote a user", e)
		}
	})
	t.Run("work slots are bounded and independent by purpose", func(t *testing.T) {
		busyLimits := isolatedAuthLimits{store: st, prefix: uuid() + ":"}
		s := &Server{cfg: cfg, store: st, authWork: newAuthWork(), authLimits: busyLimits}
		s.authWork["login"] <- struct{}{}
		s.authWork["login"] <- struct{}{}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		r.RemoteAddr = "192.0.2.7"
		if _, ok := s.beginAuth(w, r, "login", uuid()+"@example.test"); ok || w.Code != 429 {
			t.Fatal("work budget overflow", w.Code)
		}
		var count int
		if e := pool.QueryRow(t.Context(), `select count(*) from auth_rate_limits where scope=$1`, busyLimits.prefix+"login:global").Scan(&count); e != nil || count != 0 {
			t.Fatal("busy work slots consumed a shared quota", count, e)
		}
		for _, action := range []string{"register", "forgot-password", "reset-password", "verification-email"} {
			if release, ok := s.beginAuth(httptest.NewRecorder(), r, action, uuid()); ok {
				release()
			} else {
				t.Fatalf("busy login slots disabled %s", action)
			}
		}
	})
	t.Run("shared quota denial rolls back other shared counters and releases work slot", func(t *testing.T) {
		ownLimits := isolatedAuthLimits{store: st, prefix: uuid() + ":"}
		if _, e := pool.Exec(t.Context(), `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at) values($1,$2,$3,statement_timestamp()+interval '1 hour')`, ownLimits.prefix+"register:global", platform.TokenHash("server"), cfg.RateLimit(config.RateRegisterTotal)); e != nil {
			t.Fatal(e)
		}
		s := &Server{cfg: cfg, store: st, authWork: newAuthWork(), authLimits: ownLimits}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", nil)
		r.RemoteAddr = "192.0.2.8"
		if _, ok := s.beginAuth(w, r, "register", uuid()+"@example.test"); ok || w.Code != 429 || len(s.authWork["register"]) != 0 {
			t.Fatal("shared quota denial did not release work slot", w.Code, len(s.authWork["register"]))
		}
		var count int
		if e := pool.QueryRow(t.Context(), `select count(*) from auth_rate_limits where scope=any($1)`, []string{ownLimits.prefix + "register:ip", ownLimits.prefix + "register:account"}).Scan(&count); e != nil || count != 0 {
			t.Fatal("denied shared quota consumed other shared counters", count, e)
		}
		if release, ok := s.beginAuth(httptest.NewRecorder(), r, "verification-email", uuid()); ok {
			release()
		} else {
			t.Fatal("registration quota disabled verification email")
		}
	})
	t.Run("database failure is fail closed", func(t *testing.T) {
		closed, e := pgxpool.New(t.Context(), dsn)
		if e != nil {
			t.Fatal(e)
		}
		closed.Close()
		target := httptest.NewServer(newServerWithTracer(cfg, log, store.New(closed), auth.DevProvider{}, isolatedAuthLimits{store: store.New(closed), prefix: limits.prefix}, nil))
		defer target.Close()
		if code, _ := post(target, "/api/v1/auth/login", map[string]string{"email": uuid() + "@example.test", "password": "CorrectPassword123!"}, "203.0.113.4"); code != 500 {
			t.Fatal("limiter failure did not close access", code)
		}
	})
}
