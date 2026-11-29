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
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestAssignmentSubmissionRevisionPostgres(t *testing.T) {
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
	unique, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	register := func(name string, role domain.Role) (domain.User, *http.Cookie) {
		t.Helper()
		user, token, err := st.RegisterUser(ctx, name+unique+"@example.test", name, "RevisionTest123!", role, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		// These synthetic fixtures are confirmed without sending real email.
		if _, err = pool.Exec(ctx, `update users set email_verified_at=clock_timestamp() where id=$1`, user.ID); err != nil {
			t.Fatal(err)
		}
		return user, &http.Cookie{Name: store.SessionCookieName, Value: token}
	}
	tutor, tutorCookie := register("revision-tutor", domain.RoleTutor)
	student, studentCookie := register("revision-student", domain.RoleStudent)
	_, foreignCookie := register("revision-foreign-tutor", domain.RoleTutor)
	_, token, err := st.CreateInvitation(ctx, tutor, student.Email, student.DisplayName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.AcceptInvitation(ctx, student, token); err != nil {
		t.Fatal(err)
	}
	assignment, err := st.CreateAssignment(ctx, tutor, student.ID, "Revision homework", "Math", "Algebra", "Show your answer", time.Now().Add(24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if assignment.SubmissionRevision != 0 {
		t.Fatalf("unsubmitted assignment revision = %d, want 0", assignment.SubmissionRevision)
	}
	server := httptest.NewServer(NewServer(config.Config{
		RequestBodyLimitByte:     1 << 20,
		RequireEmailVerification: true,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{Enabled: false}))
	defer server.Close()
	call := func(method, path string, body any, cookie *http.Cookie, want int) []byte {
		t.Helper()
		var reader io.Reader
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, response.StatusCode, want, data)
		}
		return data
	}
	decodeAssignment := func(data []byte) domain.Assignment {
		t.Helper()
		var item domain.Assignment
		if err := json.Unmarshal(data, &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	base := "/api/v1/assignments/" + assignment.ID
	submission := func(answer string, revision any) map[string]any {
		return map[string]any{"answer": answer, "expected_submission_revision": revision}
	}
	call("POST", base+"/submit", map[string]any{"answer": "first answer"}, studentCookie, http.StatusBadRequest)
	for _, invalid := range []any{nil, -1, 1.5, "0"} {
		call("POST", base+"/submit", submission("first answer", invalid), studentCookie, http.StatusBadRequest)
	}
	call("POST", base+"/submit", submission("first answer", 1), studentCookie, http.StatusConflict)
	first := decodeAssignment(call("POST", base+"/submit", submission("first answer", assignment.SubmissionRevision), studentCookie, http.StatusOK))
	if first.SubmissionRevision != 1 || first.Answer != "first answer" {
		t.Fatalf("first submission: %+v", first)
	}
	call("POST", base+"/submit", submission("duplicate answer", 0), studentCookie, http.StatusConflict)
	call("POST", base+"/submit", submission("duplicate answer", first.SubmissionRevision), studentCookie, http.StatusUnprocessableEntity)
	read := decodeAssignment(call("GET", base, nil, tutorCookie, http.StatusOK))
	if read.SubmissionRevision != first.SubmissionRevision || read.Answer != first.Answer {
		t.Fatalf("single assignment omitted submission snapshot: %+v", read)
	}
	var page struct {
		Assignments []domain.Assignment `json:"assignments"`
	}
	if err := json.Unmarshal(call("GET", "/api/v1/assignments", nil, tutorCookie, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range page.Assignments {
		if item.ID == assignment.ID {
			found = true
			if item.SubmissionRevision != first.SubmissionRevision || item.Answer != first.Answer {
				t.Fatalf("assignment list omitted submission snapshot: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("assignment missing from list")
	}
	grade := func(revision int64, returnForRevision bool) map[string]any {
		return map[string]any{"score": 80, "feedback": "Reviewed answer", "revision": returnForRevision, "expected_submission_revision": revision}
	}
	missing := grade(first.SubmissionRevision, false)
	delete(missing, "expected_submission_revision")
	call("POST", base+"/grade", missing, tutorCookie, http.StatusBadRequest)
	for _, invalid := range []any{nil, 0, -1, 1.5, "1"} {
		body := grade(first.SubmissionRevision, false)
		body["expected_submission_revision"] = invalid
		call("POST", base+"/grade", body, tutorCookie, http.StatusBadRequest)
	}
	returned := decodeAssignment(call("POST", base+"/grade", grade(first.SubmissionRevision, true), tutorCookie, http.StatusOK))
	if returned.Status != "revision" || returned.SubmissionRevision != first.SubmissionRevision {
		t.Fatalf("return for revision changed the answer revision: %+v", returned)
	}
	second := decodeAssignment(call("POST", base+"/submit", submission("second answer", returned.SubmissionRevision), studentCookie, http.StatusOK))
	if second.SubmissionRevision != first.SubmissionRevision+1 || second.Answer != "second answer" || second.Score != nil || second.Feedback != "" {
		t.Fatalf("resubmission did not advance and clear grading: %+v", second)
	}
	for _, returnForRevision := range []bool{false, true} {
		call("POST", base+"/grade", grade(first.SubmissionRevision, returnForRevision), tutorCookie, http.StatusConflict)
	}
	for _, revision := range []int64{first.SubmissionRevision, second.SubmissionRevision} {
		call("POST", base+"/grade", grade(revision, false), foreignCookie, http.StatusNotFound)
	}
	current := decodeAssignment(call("GET", base, nil, tutorCookie, http.StatusOK))
	if current.Status != "submitted" || current.Answer != second.Answer || current.SubmissionRevision != second.SubmissionRevision || current.Score != nil || current.Feedback != "" {
		t.Fatalf("stale/foreign grade modified the new submission: %+v", current)
	}
	// Reopening the assignment must not make an earlier editor snapshot writable again.
	reopened := decodeAssignment(call("POST", base+"/grade", grade(second.SubmissionRevision, true), tutorCookie, http.StatusOK))
	call("POST", base+"/submit", submission("stale answer", returned.SubmissionRevision), studentCookie, http.StatusConflict)
	current = decodeAssignment(call("GET", base, nil, studentCookie, http.StatusOK))
	if current.Status != "revision" || current.Answer != second.Answer || current.SubmissionRevision != second.SubmissionRevision || current.Score == nil || *current.Score != 80 || current.Feedback != "Reviewed answer" {
		t.Fatalf("stale submission modified the reopened assignment: %+v", current)
	}
	third := decodeAssignment(call("POST", base+"/submit", submission("third answer", reopened.SubmissionRevision), studentCookie, http.StatusOK))
	if third.Status != "submitted" || third.SubmissionRevision != second.SubmissionRevision+1 || third.Answer != "third answer" || third.Score != nil || third.Feedback != "" {
		t.Fatalf("current resubmission after conflict: %+v", third)
	}
	graded := decodeAssignment(call("POST", base+"/grade", grade(third.SubmissionRevision, false), tutorCookie, http.StatusOK))
	if graded.Status != "done" || graded.Score == nil || *graded.Score != 80 || graded.Answer != third.Answer || graded.SubmissionRevision != third.SubmissionRevision {
		t.Fatalf("current submission grade: %+v", graded)
	}
	if _, err = pool.Exec(ctx, `update assignment_submissions set submission_revision=0 where assignment_id=$1`, assignment.ID); err == nil {
		t.Fatal("database accepted a nonpositive submission revision")
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("nonpositive revision error: %v", err)
		}
	}
}
