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

func TestTelegramStudentSyncPostgres(t *testing.T) {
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
	newID := func() string {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	tutor, tutorCookie := fixtureTutor(t, st, newID()+"@example.test", "Linked tutor", "password123")
	otherTutor, _ := fixtureTutor(t, st, newID()+"@example.test", "Other tutor", "password123")
	registerStudent := func(name string) (domain.User, *http.Cookie) {
		t.Helper()
		student, session, err := st.RegisterUser(ctx, newID()+"@example.test", name, "password123", domain.RoleStudent, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return student, &http.Cookie{Name: store.SessionCookieName, Value: session}
	}
	botStudent, botStudentCookie := registerStudent("Invited from Telegram")
	webStudent, webStudentCookie := registerStudent("Invited from website")
	otherStudent, _ := registerStudent("Other tutor's student")
	if _, err := pool.Exec(ctx, "update users set email_verified_at=now() where id=$1", tutor.ID); err != nil {
		t.Fatal(err)
	}
	_, token, err := st.CreateInvitation(ctx, otherTutor, otherStudent.Email, otherStudent.DisplayName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptInvitation(ctx, otherStudent, token); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		TelegramBridgeSecret: "test-only-machine-credential-not-for-use", TelegramBridgeChatID: 421,
		TutorApplicationOwnerEmail: tutor.Email, RequestBodyLimitByte: 1 << 20,
		CORSAllowedOrigins: []string{"https://example.test"},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
	call := func(cookie *http.Cookie, method, path string, input, out any, status int, keys ...string) []byte {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		uri := "/api/v1/" + path
		if suffix, ok := strings.CutPrefix(path, "telegram/"); ok {
			uri = telegram.BridgeEndpoint + "/" + suffix
		}
		r := httptest.NewRequestWithContext(ctx, method, uri, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		for _, key := range keys {
			r.Header.Add("Idempotency-Key", key)
		}
		if cookie == nil {
			r.Header.Set("Authorization", "Bearer "+cfg.TelegramBridgeSecret)
			r.Header.Set("X-Telegram-Private-Chat-Id", "421")
		} else {
			r.AddCookie(cookie)
			r.Header.Set("Origin", "https://example.test")
		}
		w := httptest.NewRecorder()
		if cookie == nil {
			botHandler.ServeHTTP(w, r)
		} else {
			handler.ServeHTTP(w, r)
		}
		if w.Code != status {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Body.Bytes()
	}

	const rosterPath = "telegram/students"
	const addCardPath = "telegram/planner/students"
	const botInvitePath = "telegram/invitations"
	call(tutorCookie, "GET", rosterPath, nil, nil, 404)
	call(nil, "GET", rosterPath+"?offset=-1", nil, nil, 400)
	call(nil, "POST", addCardPath, map[string]string{"name": "Untrusted", "request_id": newID(), "owner_id": tutor.ID}, nil, 400)
	call(nil, "POST", botInvitePath, map[string]string{"student_email": botStudent.Email, "organization_id": tutor.OrganizationID}, nil, 400)
	inviteInput := map[string]string{"student_email": botStudent.Email}
	call(nil, "POST", botInvitePath, inviteInput, nil, 400, "bad-key")
	call(nil, "POST", botInvitePath, inviteInput, nil, 400, newID(), newID())

	type invitationResponse struct {
		Invitation domain.Invitation `json:"invitation"`
		Token      string            `json:"token"`
		AcceptURL  string            `json:"accept_url"`
	}
	var botInvite, botReplay invitationResponse
	inviteID := newID()
	call(nil, "POST", botInvitePath, inviteInput, &botInvite, 201, inviteID)
	if botInvite.Token == "" || botInvite.AcceptURL != "/invite/"+botInvite.Token || botInvite.Invitation.ID != inviteID ||
		botInvite.Invitation.CreatedAt.IsZero() || botInvite.Invitation.ExpiresAt.IsZero() {
		t.Fatal("unexpected invitation URL")
	}
	call(nil, "POST", botInvitePath, inviteInput, &botReplay, 201, inviteID)
	if botReplay.Token != botInvite.Token || botReplay.AcceptURL != botInvite.AcceptURL || botReplay.Invitation.ID != botInvite.Invitation.ID ||
		!botReplay.Invitation.CreatedAt.Equal(botInvite.Invitation.CreatedAt) || !botReplay.Invitation.ExpiresAt.Equal(botInvite.Invitation.ExpiresAt) {
		t.Fatal("Telegram retry did not replay the existing invitation")
	}
	var total, minimal int
	if err := pool.QueryRow(ctx, `select count(*), count(*) filter (where actor_id=$2 and organization_id=$3 and metadata='{}'::jsonb)
		from audit_events where action='invitation.created' and resource_type='invitation' and resource_id=$1`,
		inviteID, tutor.ID, tutor.OrganizationID).Scan(&total, &minimal); err != nil {
		t.Fatal(err)
	}
	if total != 1 || minimal != 1 {
		t.Fatal("the Telegram invitation must produce one minimal audit event")
	}
	call(nil, "POST", botInvitePath, map[string]string{"student_email": webStudent.Email}, nil, 409, inviteID)
	call(webStudentCookie, "POST", "invitations/"+botInvite.Token+"/accept", nil, nil, 403)
	var roster domain.TutorRosterPage
	call(nil, "GET", rosterPath, nil, &roster, 200)
	if roster.Students == nil || len(roster.Students) != 0 {
		t.Fatal("pending or unrelated student visible in the roster")
	}
	var botRelation domain.Relation
	call(botStudentCookie, "POST", "invitations/"+botInvite.Token+"/accept", nil, &botRelation, 201)
	var webRelations struct{ Relations []domain.Relation }
	call(tutorCookie, "GET", "relations", nil, &webRelations, 200)
	if len(webRelations.Relations) != 1 || webRelations.Relations[0].ID != botRelation.ID || botRelation.StudentID != botStudent.ID {
		t.Fatal("website did not read the accepted Telegram invitation")
	}

	var webInvite struct{ Token string }
	call(tutorCookie, "POST", "invitations", map[string]string{"student_email": webStudent.Email}, &webInvite, 201)
	var webRelation domain.Relation
	call(webStudentCookie, "POST", "invitations/"+webInvite.Token+"/accept", nil, &webRelation, 201)
	body := call(nil, "GET", rosterPath, nil, &roster, 200)
	wantRoster := map[string]domain.TutorRosterStudent{
		botStudent.ID: {ID: botStudent.ID, Name: botStudent.DisplayName, RelationID: botRelation.ID},
		webStudent.ID: {ID: webStudent.ID, Name: webStudent.DisplayName, RelationID: webRelation.ID},
	}
	if len(roster.Students) != len(wantRoster) || roster.NextOffset != nil || bytes.Contains(body, []byte("@example.test")) {
		t.Fatal("unexpected Telegram roster projection")
	}
	for _, profile := range roster.Students {
		if profile != wantRoster[profile.ID] {
			t.Fatal("incorrect roster entry")
		}
	}
	if _, err := pool.Exec(ctx, "update relations set status='blocked' where id=$1", webRelation.ID); err != nil {
		t.Fatal(err)
	}
	call(nil, "GET", rosterPath, nil, &roster, 200)
	if len(roster.Students) != 1 || roster.Students[0].ID != botStudent.ID {
		t.Fatal("inactive relationship visible in the roster")
	}

	input := map[string]string{"request_id": newID(), "name": " Telegram card "}
	var card telegramPlanCard
	cardBody := call(nil, "POST", addCardPath, input, &card, 201)
	if bytes.Contains(cardBody, []byte("price_kopecks")) {
		t.Fatal("bot received the tariff of a new card")
	}
	call(nil, "POST", addCardPath, input, nil, 201)
	call(nil, "POST", addCardPath, map[string]string{"request_id": newID(), "name": "telegram card"}, nil, 409)
	call(nil, "POST", addCardPath, map[string]string{"request_id": input["request_id"], "name": "Different card"}, nil, 409)
	var webPlan domain.TutorPlan
	call(tutorCookie, "GET", "tutor-planner", nil, &webPlan, 200)
	if webPlan.Revision != 1 || len(webPlan.Students) != 1 || telegramCard(webPlan.Students[0]) != card || card.Name != "Telegram card" || card.RelationID != "" ||
		webPlan.Students[0].Duration != webPlan.Calculator.Duration || webPlan.Students[0].PriceKopecks != webPlan.Calculator.PriceKopecks {
		t.Fatal("website cannot see the shared Telegram card exactly once")
	}
	webCard := domain.PlanStudent{ID: newID(), Name: "Website card", Duration: 40, PriceKopecks: 170000, Contact: "@private_fixture"}
	webPlan.Students = append(webPlan.Students, webCard)
	call(tutorCookie, "PUT", "tutor-planner", webPlan, nil, 200)
	var botPlan struct{ Students []telegramPlanCard }
	planBody := call(nil, "GET", "telegram/planner", nil, &botPlan, 200)
	if len(botPlan.Students) != 2 || botPlan.Students[1] != telegramCard(webCard) || bytes.Contains(planBody, []byte("170000")) || bytes.Contains(planBody, []byte(webCard.Contact)) {
		t.Fatal("Telegram cannot see the shared website card")
	}
}
