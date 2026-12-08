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
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestTeachingRelationEndPostgres(t *testing.T) {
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
	register := func(role domain.Role) (domain.User, string) {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		user, token, err := st.RegisterUser(ctx, id+"@example.test", "Relation test", "Password123!", role, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return user, token
	}
	tutor, tutorSession := register(domain.RoleTutor)
	student, studentSession := register(domain.RoleStudent)
	_, foreignSession := register(domain.RoleTutor)
	newInvitation := func() string {
		t.Helper()
		_, token, err := st.CreateInvitation(ctx, tutor, student.Email, "")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	relation, err := st.AcceptInvitation(ctx, student, newInvitation())
	if err != nil {
		t.Fatal(err)
	}
	oldInvitation := newInvitation()
	secondOldInvitation := newInvitation()
	cfg := config.Config{RequestBodyLimitByte: 1 << 20}
	api := NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{})
	call := func(method, path, session string, body any, want int, out any) {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(encoded))
		if session != "" {
			req.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: session})
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d (%s)", method, path, w.Code, want, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	assignment := func(title string) string {
		t.Helper()
		item, err := st.CreateAssignment(ctx, tutor, student.ID, title, "", "", "Exercise text", time.Now().Add(time.Hour), 100)
		if err != nil {
			t.Fatal(err)
		}
		return "/api/v1/assignments/" + item.ID
	}
	unsent, returned, awaitingGrade := assignment("Unsent"), assignment("Returned"), assignment("Awaiting grade")
	first := map[string]any{"answer": "Initial answer", "expected_submission_revision": 0}
	retry := map[string]any{"answer": "Revised answer", "expected_submission_revision": 1}
	grade := map[string]any{"score": 20, "expected_submission_revision": 1, "revision": true}
	call("POST", returned+"/submit", studentSession, first, 200, nil)
	call("POST", returned+"/grade", tutorSession, grade, 200, nil)
	call("POST", awaitingGrade+"/submit", studentSession, first, 200, nil)
	call("GET", awaitingGrade, foreignSession, nil, 404, nil)
	call("POST", awaitingGrade+"/grade", foreignSession, grade, 404, nil)

	now := time.Now().UTC().Truncate(time.Second)
	startsAt, endsAt := now.Add(30*time.Minute), now.Add(90*time.Minute)
	lesson, err := st.CreateLesson(ctx, tutor, relation.ID, "Upcoming lesson", startsAt, endsAt)
	if err != nil {
		t.Fatal(err)
	}
	workflow := "/api/v1/lessons/" + lesson.ID + "/workflow"
	call("GET", workflow, tutorSession, nil, 200, nil)
	countNotifications := func() int {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, `select count(*) from notifications where user_id in($1,$2)`, tutor.ID, student.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	beforeEnd := countNotifications()

	end := "/api/v1/relations/" + relation.ID + "/end"
	call("POST", end, "", nil, 401, nil)
	call("POST", end, foreignSession, nil, 404, nil)
	call("POST", end, tutorSession, nil, 204, nil)
	call("POST", end, studentSession, nil, 204, nil)
	var status string
	var actorID string
	var auditCount int
	if err = pool.QueryRow(ctx, `select r.status,
		(select actor_id::text from audit_events where resource_id=r.id and action='relation.ended' and resource_type='relation' limit 1),
		(select count(*) from audit_events where resource_id=r.id and action='relation.ended' and resource_type='relation')
		from relations r where r.id=$1`, relation.ID).Scan(&status, &actorID, &auditCount); err != nil || status != "ended" || actorID != tutor.ID || auditCount != 1 {
		t.Fatalf("relation end status/audit: %s %s %d %v", status, actorID, auditCount, err)
	}

	call("POST", unsent+"/submit", studentSession, first, 404, nil)
	call("POST", returned+"/submit", studentSession, retry, 404, nil)
	call("POST", awaitingGrade+"/grade", tutorSession, grade, 404, nil)
	grade["revision"] = false
	call("POST", awaitingGrade+"/grade", tutorSession, grade, 404, nil)
	call("POST", "/api/v1/assignments", tutorSession, map[string]any{"student_id": student.ID,
		"title": "New task", "body": "Task body", "due_at": endsAt, "max_score": 100}, 404, nil)
	for _, session := range []string{tutorSession, studentSession} {
		var history domain.Assignment
		call("GET", returned, session, nil, 200, &history)
		if !history.ReadOnly || history.Status != "revision" || history.Answer != "Initial answer" || history.SubmissionRevision != 1 {
			t.Fatalf("unexpected read-only assignment history: %+v", history)
		}
	}
	call("GET", returned, foreignSession, nil, 404, nil)
	var tutorDashboard, studentDashboard dashboardResponse
	call("GET", "/api/v1/dashboard?include=assignment_summary", tutorSession, nil, 200, &tutorDashboard)
	call("GET", "/api/v1/dashboard?include=assignment_summary", studentSession, nil, 200, &studentDashboard)
	if tutorDashboard.AssignmentSummary == nil || studentDashboard.AssignmentSummary == nil ||
		tutorDashboard.AssignmentSummary.ReviewTotal != 0 || studentDashboard.AssignmentSummary.Open != nil {
		t.Fatalf("ended relationship still produced actionable assignments: tutor %+v student %+v", tutorDashboard.AssignmentSummary, studentDashboard.AssignmentSummary)
	}
	call("GET", workflow, tutorSession, nil, 404, nil)
	call("PATCH", workflow, tutorSession, map[string]any{"action": "cancel", "revision": 0}, 404, nil)
	call("POST", "/api/v1/lessons", tutorSession, map[string]any{"relation_id": relation.ID,
		"title": "Another lesson", "starts_at": startsAt, "ends_at": endsAt}, 422, nil)
	calendarQuery := url.Values{"from": {now.Format(time.RFC3339)}, "to": {endsAt.Format(time.RFC3339)}}
	var calendar store.CalendarLessonsPage
	call("GET", "/api/v1/calendar/lessons?"+calendarQuery.Encode(), studentSession, nil, 200, &calendar)
	if len(calendar.Lessons) != 1 || calendar.Lessons[0].ID != lesson.ID {
		t.Fatalf("calendar history was lost: %+v", calendar)
	}
	if err := st.EnqueueLessonReminders(ctx, now); err != nil {
		t.Fatal(err)
	}
	if count := countNotifications(); count != beforeEnd {
		t.Fatalf("notification history changed or revoked action sent new notifications: got %d, want %d", count, beforeEnd)
	}

	const invite = "/api/v1/invitations/"
	call("POST", invite+oldInvitation+"/accept", studentSession, nil, 422, nil)
	call("POST", invite+newInvitation()+"/accept", studentSession, nil, 201, nil)
	call("POST", invite+secondOldInvitation+"/accept", studentSession, nil, 422, nil)
}
