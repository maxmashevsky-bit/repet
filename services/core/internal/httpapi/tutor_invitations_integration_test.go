package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestPublicRegistrationRejectsRole(t *testing.T) {
	server := NewServer(config.Config{RequestBodyLimitByte: 1 << 20}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, auth.DevProvider{})
	for _, member := range []string{`"role":"tutor"`, `"role":"admin"`, `"role":"student"`, `"Role":"tutor"`, `"role":null`} {
		body := `{"display_name":"Open signup","email":"open@example.test","password":"FixtureSignup123!","accept_terms":true,` + member + `}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		if res.Code != http.StatusBadRequest || len(res.Result().Cookies()) != 0 {
			t.Errorf("register with %s returned %d and %d cookies", member, res.Code, len(res.Result().Cookies()))
		}
	}
}

func TestTutorInvitationPostgres(t *testing.T) {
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
	smtp, messages := testSMTP(t)
	// Redemption requires a verified address even when the global email gate is off.
	cfg := config.Config{RequestBodyLimitByte: 1 << 20, SMTPAddr: smtp, SMTPFrom: "no-reply@example.test", AppPublicURL: "http://example.test"}
	server := NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{Enabled: true})
	const acceptPath = "/api/v1/auth/tutor-invitations/accept"
	const password = "TutorInvitation123!"
	unique, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}

	buildRequest := func(method, path string, body any, cookie *http.Cookie) *http.Request {
		t.Helper()
		var reader io.Reader
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		return req
	}
	call := func(method, path string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		res := httptest.NewRecorder()
		server.ServeHTTP(res, buildRequest(method, path, body, cookie))
		if res.Code != want {
			t.Fatalf("%s %s status = %d, want %d: %s", method, path, res.Code, want, res.Body)
		}
		return res
	}
	readUser := func(res *httptest.ResponseRecorder) domain.User {
		t.Helper()
		var out struct {
			User domain.User `json:"user"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.User
	}
	register := func(email string) (domain.User, *http.Cookie) {
		t.Helper()
		res := call(http.MethodPost, "/api/v1/auth/register", map[string]any{
			"email": email, "display_name": "New account", "password": password, "accept_terms": true,
		}, nil, http.StatusCreated)
		user := readUser(res)
		if user.Role != domain.RoleStudent || user.EmailVerified {
			t.Fatalf("new account is not an unverified student: %+v", user)
		}
		for _, cookie := range res.Result().Cookies() {
			if cookie.Name == store.SessionCookieName {
				return user, cookie
			}
		}
		t.Fatal("signup did not set a session cookie")
		return user, nil
	}
	verify := func(cookie *http.Cookie) {
		t.Helper()
		call(http.MethodPost, "/api/v1/auth/verification-email", map[string]any{}, cookie, http.StatusOK)
		if claimed, err := processAuthEmail(ctx, cfg, st, store.VerificationMail); err != nil || !claimed {
			t.Fatalf("verification job: claimed=%t err=%v", claimed, err)
		}
		select {
		case message := <-messages:
			link := regexp.MustCompile(`http://example.test/verify-email#token=([A-Za-z0-9_-]+)`).FindStringSubmatch(message)
			if len(link) != 2 {
				t.Fatal("expected an email confirmation link")
			}
			call(http.MethodPost, "/api/v1/auth/verify-email", map[string]string{"token": link[1]}, cookie, http.StatusOK)
		case <-time.After(time.Second):
			t.Fatal("SMTP did not receive confirmation")
		}
	}
	issue := func(email string) string {
		t.Helper()
		token, err := st.IssueTutorInvite(ctx, email)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	accept := func(token string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		return call(http.MethodPost, acceptPath, map[string]string{"token": token}, cookie, want)
	}

	intendedEmail := "invited-" + unique + "@example.test"
	firstToken := issue(" " + strings.ToUpper(intendedEmail) + " ")
	accept(firstToken, nil, http.StatusUnauthorized)
	intended, intendedCookie := register(intendedEmail)
	accept(firstToken, intendedCookie, http.StatusForbidden)
	devRequest := buildRequest(http.MethodPost, acceptPath, map[string]string{"token": firstToken}, nil)
	devRequest.Header.Set("X-Dev-User-ID", intended.ID)
	devRequest.Header.Set("X-Dev-Email", intended.Email)
	devRequest.Header.Set("X-Dev-Role", "student")
	devResponse := httptest.NewRecorder()
	server.ServeHTTP(devResponse, devRequest)
	if devResponse.Code != http.StatusUnauthorized {
		t.Fatalf("development principal was accepted without a session: %d", devResponse.Code)
	}
	foreign, foreignCookie := register("foreign-" + unique + "@example.test")
	if _, err := st.IssueTutorInvite(ctx, foreign.Email); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("operator invited a pre-existing account: %v", err)
	}
	verify(foreignCookie)
	accept(firstToken, foreignCookie, http.StatusNotFound)
	verify(intendedCookie)
	accept("not-a-token", intendedCookie, http.StatusBadRequest)
	accept(strings.Repeat("A", 43), intendedCookie, http.StatusNotFound)
	call(http.MethodPost, acceptPath, map[string]string{"token": firstToken, "role": "tutor"}, intendedCookie, http.StatusBadRequest)
	studentInvitation := map[string]string{"student_email": foreign.Email}
	call(http.MethodPost, "/api/v1/invitations", studentInvitation, intendedCookie, http.StatusForbidden)
	call(http.MethodPost, "/api/v1/profile", map[string]string{"display_name": "New account", "role": "tutor"}, intendedCookie, http.StatusBadRequest)

	if _, err := pool.Exec(ctx, `update tutor_invitations set expires_at=created_at+interval '1 microsecond' where token_hash=$1`, platform.TokenHash(firstToken)); err != nil {
		t.Fatal(err)
	}
	accept(firstToken, intendedCookie, http.StatusNotFound)
	renewed := issue(intendedEmail)
	accept(firstToken, intendedCookie, http.StatusNotFound)
	var inviteID, tokenHash string
	if err := pool.QueryRow(ctx, `select id::text,token_hash from tutor_invitations where organization_id=$1 and email=$2`, intended.OrganizationID, intended.Email).Scan(&inviteID, &tokenHash); err != nil {
		t.Fatal(err)
	}
	if tokenHash != platform.TokenHash(renewed) || renewed == firstToken {
		t.Fatal("renewal must replace the token and store only its digest")
	}
	otherSession, err := st.CreateSession(ctx, intended, "another browser", "127.0.0.2")
	if err != nil {
		t.Fatal(err)
	}

	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		req := buildRequest(http.MethodPost, acceptPath, map[string]string{"token": renewed}, intendedCookie)
		go func() {
			res := httptest.NewRecorder()
			server.ServeHTTP(res, req)
			responses <- res
		}()
	}
	var promotedCookie *http.Cookie
	denied := 0
	for range 2 {
		res := <-responses
		if res.Code == http.StatusUnauthorized {
			denied++
			continue
		}
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), renewed) {
			t.Fatalf("concurrent redemption returned %d or echoed the token", res.Code)
		}
		user := readUser(res)
		if user.ID != intended.ID || user.Role != domain.RoleTutor || !user.EmailVerified {
			t.Fatalf("redemption returned an unexpected account: %+v", user)
		}
		for _, cookie := range res.Result().Cookies() {
			if cookie.Name == store.SessionCookieName {
				promotedCookie = cookie
			}
		}
	}
	if denied != 1 || promotedCookie == nil || promotedCookie.Value == intendedCookie.Value {
		t.Fatal("promotion did not rotate the session exactly once")
	}
	accept(renewed, foreignCookie, http.StatusNotFound)
	accept(renewed, promotedCookie, http.StatusOK)
	call(http.MethodGet, "/api/v1/me", nil, intendedCookie, http.StatusUnauthorized)
	call(http.MethodGet, "/api/v1/me", nil, &http.Cookie{Name: store.SessionCookieName, Value: otherSession}, http.StatusUnauthorized)
	call(http.MethodPost, "/api/v1/invitations", studentInvitation, promotedCookie, http.StatusCreated)
	call(http.MethodPost, "/api/v1/auth/tutor-invitations", map[string]string{"email": foreign.Email}, promotedCookie, http.StatusNotFound)
	var acceptedBy string
	var accepted, profile bool
	var issuedAudits, acceptedAudits int
	if err := pool.QueryRow(ctx, `
		select accepted_by::text, accepted_at is not null,
		       exists(select 1 from tutor_profiles where user_id=$2),
		       (select count(*) from audit_events where resource_id=$1 and resource_type='tutor_invitation' and action='identity.tutor_invitation_issued' and actor_id is null),
		       (select count(*) from audit_events where resource_id=$1 and resource_type='tutor_invitation' and action='identity.tutor_invitation_accepted' and actor_id=$2)
		from tutor_invitations where id=$1`, inviteID, intended.ID).Scan(&acceptedBy, &accepted, &profile, &issuedAudits, &acceptedAudits); err != nil {
		t.Fatal(err)
	}
	if acceptedBy != intended.ID || !accepted || !profile || issuedAudits != 2 || acceptedAudits != 1 {
		t.Fatalf("invalid durable grant: accepted by %s, accepted=%t, profile=%t, audit counts=%d/%d", acceptedBy, accepted, profile, issuedAudits, acceptedAudits)
	}
	if _, err := st.IssueTutorInvite(ctx, intended.Email); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("operator could renew a consumed invitation: %v", err)
	}
}
