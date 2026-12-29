package httpapi

import (
	"bytes"
	"encoding/base32"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestPrivilegedMFAPostgres(t *testing.T) {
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
	if err = store.Migrate(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	const password = "AuthFixture1234!"
	const newPassword = "UpdatedFixture1234!"
	key := bytes.Repeat([]byte{42}, 32) // Test fixture encryption key.
	cfg := config.Config{RequestBodyLimitByte: 1 << 20, RequireEmailVerification: true, RequirePrivilegedMFA: true, AuthMFAKey: key, CookieSecure: true}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := NewServer(cfg, log, st, auth.DevProvider{})
	cookie := func(token string) *http.Cookie { return &http.Cookie{Name: store.SessionCookieName, Value: token} }
	call := func(handler http.Handler, method, path string, input any, session *http.Cookie, want int, wantBody string) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(input)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if session != nil {
			req.AddCookie(session)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != want || !bytes.Contains(out.Body.Bytes(), []byte(wantBody)) {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, out.Code, want, out.Body)
		}
		return out
	}
	fixture := func(role domain.Role) (domain.User, *http.Cookie) {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		user, session, err := st.RegisterUser(ctx, id+"@example.test", "MFA fixture", password, role, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `update users set email_verified_at=clock_timestamp() where id=$1`, user.ID); err != nil {
			t.Fatal(err)
		}
		return user, cookie(session)
	}
	loginPath := "/api/v1/auth/login"
	enrollPath := "/api/v1/auth/mfa/enroll"
	confirmPath := "/api/v1/auth/mfa/confirm"
	protectedPath := "/api/v1/dashboard?include=relations"
	teacher, priorSession := fixture(domain.RoleTutor)
	_, studentSession := fixture(domain.RoleStudent)
	_, foreignSession := fixture(domain.RoleTutor)
	enroll := map[string]string{"password": password}
	call(server, http.MethodPost, enrollPath, enroll, nil, 401, "")
	call(server, http.MethodPost, enrollPath, enroll, studentSession, 403, "")
	if _, err := pool.Exec(ctx, "update users set email_verified_at=null where id=$1", teacher.ID); err != nil {
		t.Fatal(err)
	}
	call(server, http.MethodGet, protectedPath, nil, priorSession, 403, "email_unverified")
	call(server, http.MethodPost, enrollPath, enroll, priorSession, 403, "email_unverified")
	if _, err := pool.Exec(ctx, "update users set email_verified_at=clock_timestamp() where id=$1", teacher.ID); err != nil {
		t.Fatal(err)
	}
	call(server, http.MethodGet, protectedPath, nil, priorSession, 403, "mfa_setup_required")
	call(server, http.MethodGet, protectedPath, nil, studentSession, 200, "")
	credentials := map[string]string{"email": teacher.Email, "password": password}
	pending := call(server, http.MethodPost, loginPath, credentials, nil, 200, `"mfa_setup_required":true`).Result().Cookies()[0]
	call(server, http.MethodGet, protectedPath, nil, pending, 403, "mfa_setup_required")
	call(server, http.MethodPost, enrollPath, map[string]string{"password": "wrong"}, pending, 401, "")
	var setup struct {
		Key string `json:"setup_key"`
	}
	out := call(server, http.MethodPost, enrollPath, enroll, pending, 200, "setup_key")
	if err := json.Unmarshal(out.Body.Bytes(), &setup); err != nil {
		t.Fatal(err)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.Key)
	if err != nil || len(secret) != 20 {
		t.Fatal("unexpected TOTP key")
	}
	var encrypted []byte
	if err := pool.QueryRow(ctx, `select encrypted_secret from account_totp where user_id=$1`, teacher.ID).Scan(&encrypted); err != nil || bytes.Contains(encrypted, secret) {
		t.Fatalf("TOTP key was not encrypted: %v", err)
	}
	step := time.Now().Unix() / 30
	confirmation := map[string]string{"code": auth.TOTPCode(secret, step)}
	call(server, http.MethodPost, confirmPath, confirmation, priorSession, 422, "")
	call(server, http.MethodPost, confirmPath, confirmation, foreignSession, 422, "")
	confirmed := call(server, http.MethodPost, confirmPath, confirmation, pending, 200, "recovery_codes")
	var recovery struct {
		Codes []string `json:"recovery_codes"`
	}
	if err := json.Unmarshal(confirmed.Body.Bytes(), &recovery); err != nil || len(recovery.Codes) != 8 {
		t.Fatal("one-time fallback codes missing")
	}
	current := confirmed.Result().Cookies()[0]
	if !current.HttpOnly || !current.Secure || current.SameSite != http.SameSiteLaxMode ||
		current.Path != "/" || current.Domain != "" || current.MaxAge <= 0 {
		t.Fatalf("unexpected session cookie attributes after MFA")
	}
	if current.Value == pending.Value {
		t.Fatal("enrollment did not rotate the session")
	}
	call(server, http.MethodGet, protectedPath, nil, current, 200, `"mfa_enabled":true`)
	call(server, http.MethodGet, protectedPath, nil, pending, 401, "")
	call(server, http.MethodGet, protectedPath, nil, priorSession, 401, "")
	call(server, http.MethodPost, loginPath, credentials, nil, 401, "mfa_required")
	credentials["mfa_code"] = confirmation["code"]
	call(server, http.MethodPost, loginPath, credentials, nil, 401, "unauthorized")
	credentials["mfa_code"] = auth.TOTPCode(secret, step+1)
	totpSession := call(server, http.MethodPost, loginPath, credentials, nil, 200, `"mfa_enabled":true`).Result().Cookies()[0]
	call(server, http.MethodGet, protectedPath, nil, totpSession, 200, "")
	credentials["mfa_code"] = recovery.Codes[0]
	backupSession := call(server, http.MethodPost, loginPath, credentials, nil, 200, "").Result().Cookies()[0]
	call(server, http.MethodPost, loginPath, credentials, nil, 401, "unauthorized")

	reset, _, err := st.IssuePasswordReset(ctx, teacher.Email)
	if err != nil || reset == "" {
		t.Fatalf("issue reset: %v", err)
	}
	call(server, http.MethodPost, "/api/v1/auth/reset-password", map[string]string{"token": reset, "password": newPassword}, nil, 200, "")
	call(server, http.MethodGet, protectedPath, nil, backupSession, 401, "")
	call(server, http.MethodGet, protectedPath, nil, totpSession, 401, "")
	delete(credentials, "mfa_code")
	credentials["password"] = newPassword
	compatibilityCfg := cfg
	compatibilityCfg.RequirePrivilegedMFA = false
	compatible := NewServer(compatibilityCfg, log, st, auth.DevProvider{})
	call(compatible, http.MethodPost, loginPath, credentials, nil, 401, "mfa_required")
	credentials["mfa_code"] = recovery.Codes[1]
	call(compatible, http.MethodPost, loginPath, credentials, nil, 200, `"mfa_enabled":true`)

	admin, oldAdminSession := fixture(domain.RoleStudent)
	if _, err := pool.Exec(ctx, `update users set role='admin' where id=$1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	call(server, http.MethodGet, "/api/v1/me", nil, oldAdminSession, 401, "")
	adminSession := call(server, http.MethodPost, loginPath, map[string]string{"email": admin.Email, "password": password}, nil, 200, `"mfa_setup_required":true`).Result().Cookies()[0]
	call(server, http.MethodGet, protectedPath, nil, adminSession, 403, "mfa_setup_required")
	call(server, http.MethodPost, enrollPath, enroll, adminSession, 200, "setup_key")
}
