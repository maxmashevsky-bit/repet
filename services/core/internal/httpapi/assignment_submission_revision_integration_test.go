package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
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
	"tutor-platform/services/core/internal/pdfextract"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

type assignmentPDFValidatorFixture struct{ source []byte }

func (f assignmentPDFValidatorFixture) Validate(_ context.Context, source []byte) error {
	if !bytes.Equal(f.source, source) {
		return pdfextract.ErrInvalidPDF
	}
	return nil
}

func (f assignmentPDFValidatorFixture) Extract(context.Context, []byte) (pdfextract.Result, error) {
	return pdfextract.Result{}, pdfextract.ErrInvalidPDF
}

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
	pdf := []byte("%PDF-1.7\nexample\n%%EOF\n")
	st := store.NewWithPDF(pool, nil, assignmentPDFValidatorFixture{source: pdf})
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
		AuthRateLimitsEnabled:    true,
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
	cardsPath := "/api/v1/assignments?view=cards&filter=review&q=homework"
	for _, cookie := range []*http.Cookie{tutorCookie, studentCookie, foreignCookie} {
		data := call("GET", cardsPath, nil, cookie, http.StatusOK)
		var cards store.AssignmentCardsPage
		if err := json.Unmarshal(data, &cards); err != nil {
			t.Fatal(err)
		}
		if cookie == foreignCookie {
			if len(cards.Assignments) != 0 {
				t.Fatalf("foreign assignment cards: %s", data)
			}
			continue
		}
		if len(cards.Assignments) != 1 || cards.Assignments[0].ID != assignment.ID ||
			cards.Assignments[0].SubmissionRevision != first.SubmissionRevision || cards.NextOffset != 1 || cards.HasMore {
			t.Fatalf("unexpected assignment cards: %s", data)
		}
		for _, omitted := range []string{`"body"`, `"answer"`, `"feedback"`, `"files"`} {
			if bytes.Contains(data, []byte(omitted)) {
				t.Fatalf("unexpected %s in assignment cards: %s", omitted, data)
			}
		}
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
	t.Run("dashboard returns a limited preview and an exact review count", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `insert into assignments(id,organization_id,tutor_id,student_id,title,subject,topic,body,status,due_at,max_score)
			select gen_random_uuid(),$1,$2,$3,'Review '||n,'Math','Algebra','PRIVATE_CONDITION','submitted',now()+n*interval '1 day',100
			from generate_series(1,101) n`, tutor.OrganizationID, tutor.ID, student.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateAssignment(ctx, tutor, student.ID, "Nearest homework", "Math", "Algebra", "PRIVATE_CONDITION", time.Now().Add(time.Hour), 100); err != nil {
			t.Fatal(err)
		}
		path := "/api/v1/dashboard?include=assignment_summary"
		var result struct {
			Summary domain.DashboardAssignments `json:"assignment_summary"`
		}
		data := call("GET", path, nil, tutorCookie, http.StatusOK)
		if bytes.Contains(data, []byte("PRIVATE_CONDITION")) || bytes.Contains(data, []byte(`"assignments"`)) {
			t.Fatalf("dashboard returned assignment details: %s", data)
		}
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if review := result.Summary.Review; result.Summary.ReviewTotal != 101 || len(review) != 3 ||
			review[0].Title != "Review 1" || review[2].Title != "Review 3" || review[0].StudentName != student.DisplayName {
			t.Fatalf("unexpected tutor summary: %+v", result.Summary)
		}
		result.Summary = domain.DashboardAssignments{}
		if err := json.Unmarshal(call("GET", path, nil, studentCookie, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		if summary := result.Summary; len(summary.Review) != 0 || summary.ReviewTotal != 0 ||
			summary.Open == nil || summary.Open.Title != "Nearest homework" ||
			summary.Checked == nil || summary.Checked.ID != assignment.ID || summary.Checked.Score == nil || *summary.Checked.Score != 80 {
			t.Fatalf("unexpected student summary: %+v", summary)
		}
		result.Summary = domain.DashboardAssignments{}
		if err := json.Unmarshal(call("GET", path, nil, foreignCookie, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		if result.Summary.ReviewTotal != 0 || len(result.Summary.Review) != 0 {
			t.Fatalf("dashboard leaked foreign assignments: %+v", result.Summary)
		}
		path = "/api/v1/assignments?view=cards&filter=review"
		for _, offset := range []int{0, 100} {
			requestPath := path
			if offset == 100 {
				requestPath += "&offset=100"
			}
			var cards store.AssignmentCardsPage
			if err := json.Unmarshal(call("GET", requestPath, nil, tutorCookie, http.StatusOK), &cards); err != nil {
				t.Fatal(err)
			}
			wantRows := 100
			if offset == 100 {
				wantRows = 1
			}
			if len(cards.Assignments) != wantRows || cards.HasMore != (offset == 0) || cards.NextOffset != offset+wantRows {
				t.Fatalf("unexpected cards pagination at offset %d: %d rows, has_more=%v, next_offset=%d",
					offset, len(cards.Assignments), cards.HasMore, cards.NextOffset)
			}
		}
	})
	t.Run("photo and PDF attachments", func(t *testing.T) {
		_, unrelatedStudent := register("revision-unrelated-student", domain.RoleStudent)
		var photo bytes.Buffer
		if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		upload := func(path string, payload any, cookie *http.Cookie, want int, files ...store.AssignmentFileInput) []byte {
			t.Helper()
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			part, err := writer.CreateFormField("payload")
			if err != nil {
				t.Fatal(err)
			}
			if err = json.NewEncoder(part).Encode(payload); err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				part, err = writer.CreateFormFile("files", file.Filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write(file.Data); err != nil {
					t.Fatal(err)
				}
			}
			if err = writer.Close(); err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, &body)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(cookie)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			res, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != want {
				t.Fatalf("%s: got %d, want %d: %s, %v", path, res.StatusCode, want, data, err)
			}
			return data
		}
		create := map[string]any{"student_id": student.ID, "title": "Фото и PDF", "body": "", "due_at": time.Now().Add(time.Hour), "max_score": 100}
		path := "/api/v1/assignments"
		upload(path, create, foreignCookie, 404, store.AssignmentFileInput{Filename: "unrecognized.txt", Data: []byte("Example")})
		upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "document.docx", Data: pdf})
		upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "fake.pdf", Data: []byte("not a PDF")})
		upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "invalid.pdf", Data: []byte("%PDF-1.7\ninvalid body\n%%EOF\n")})
		upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "incomplete.png", Data: photo.Bytes()[:36]})
		upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "fake.jpg", Data: photo.Bytes()})
		oversized := make([]byte, store.AssignmentFilesMaxBytes)
		copy(oversized, "%PDF-1.7\n")
		copy(oversized[len(oversized)-6:], "\n%%EOF")
		upload(path, create, tutorCookie, 400,
			store.AssignmentFileInput{Filename: "large.pdf", Data: oversized},
			store.AssignmentFileInput{Filename: "photo.png", Data: photo.Bytes()})
		item := decodeAssignment(upload(path, create, tutorCookie, 201, store.AssignmentFileInput{Filename: "условие.pdf", Data: pdf}))
		if len(item.Files) != 1 || item.Files[0].Purpose != "condition" || item.Files[0].ContentType != "application/pdf" {
			t.Fatalf("assignment condition files: %+v", item.Files)
		}
		base := path + "/" + item.ID
		conditionURL := base + "/files/" + item.Files[0].ID
		if got := call("GET", conditionURL, nil, studentCookie, 200); !bytes.Equal(got, pdf) {
			t.Fatal("download changed PDF bytes")
		}
		call("GET", conditionURL, nil, foreignCookie, 404)
		call("GET", conditionURL, nil, unrelatedStudent, 404)
		call("GET", path+"/"+assignment.ID+"/files/"+item.Files[0].ID, nil, tutorCookie, 404)
		// Assignment uploads retain their 5 MiB allowance when images use the chat normalizer.
		padded := append(bytes.Clone(photo.Bytes()), bytes.Repeat([]byte{' '}, 4<<20)...)
		answerFile := store.AssignmentFileInput{Filename: "ответ.png", Data: append(padded, []byte("private source metadata")...)}
		upload(base+"/submit", submission("", 1), studentCookie, 409, answerFile)
		sent := decodeAssignment(upload(base+"/submit", submission("", 0), studentCookie, 200, answerFile))
		if sent.Status != "submitted" || sent.SubmissionRevision != 1 || len(sent.Files) != 2 || sent.Files[1].ContentType != "image/png" || sent.Files[1].Purpose != "submission" {
			t.Fatalf("file-only submission: %+v", sent)
		}
		sentFile := sent.Files[1]
		if sentFile.SourceSHA256 != fmt.Sprintf("%x", sha256.Sum256(answerFile.Data)) ||
			sentFile.SHA256 != fmt.Sprintf("%x", sha256.Sum256(photo.Bytes())) {
			t.Fatalf("submission digests: %+v", sentFile)
		}
		tutorView := decodeAssignment(call("GET", base, nil, tutorCookie, 200))
		if len(tutorView.Files) != 2 || tutorView.Files[1].SourceSHA256 != "" || tutorView.Files[1].SHA256 != sentFile.SHA256 {
			t.Fatalf("tutor attachment projection: %+v", tutorView.Files)
		}
		answerURL := base + "/files/" + sent.Files[1].ID
		if got := call("GET", answerURL, nil, tutorCookie, 200); bytes.Contains(got, []byte("private source metadata")) {
			t.Fatal("original image metadata was served")
		}
		if got := call("GET", answerURL, nil, tutorCookie, 200); !bytes.Equal(got, photo.Bytes()) {
			t.Fatal("download changed photo bytes")
		}
		call("GET", answerURL, nil, foreignCookie, 404)
		call("POST", base+"/grade", grade(sent.SubmissionRevision, true), tutorCookie, 200)
		revised := decodeAssignment(upload(base+"/submit", submission("", 1), studentCookie, 200, store.AssignmentFileInput{Filename: "новый ответ.pdf", Data: pdf}))
		if revised.SubmissionRevision != 2 || len(revised.Files) != 2 || revised.Files[0].ID != item.Files[0].ID || revised.Files[1].ID == sent.Files[1].ID {
			t.Fatalf("resubmission did not replace answer files atomically: %+v", revised)
		}
		call("GET", answerURL, nil, tutorCookie, 404)
		call("POST", base+"/grade", grade(revised.SubmissionRevision, true), tutorCookie, 200)
		retained := decodeAssignment(call("POST", base+"/submit", submission("", 2), studentCookie, 200))
		if retained.SubmissionRevision != 3 || len(retained.Files) != 2 || retained.Files[1].ID != revised.Files[1].ID {
			t.Fatalf("resubmission should retain selected answer files: %+v", retained)
		}
		// Seven attachment requests by this tutor have already used the upload budget.
		for range 3 {
			upload(path, create, tutorCookie, 400, store.AssignmentFileInput{Filename: "fake.pdf", Data: []byte("not a PDF")})
		}
		upload(path, create, tutorCookie, http.StatusTooManyRequests, store.AssignmentFileInput{Filename: "allowed.pdf", Data: pdf})
		plain := map[string]any{"student_id": student.ID, "title": "Text-only task", "body": "Show your answer", "due_at": time.Now().Add(time.Hour), "max_score": 100}
		call(http.MethodPost, path, plain, tutorCookie, http.StatusCreated)
		call("POST", base+"/grade", grade(retained.SubmissionRevision, true), tutorCookie, 200)
		if _, err := pool.Exec(ctx, `update relations set status='blocked' where tutor_id=$1 and student_id=$2`, tutor.ID, student.ID); err != nil {
			t.Fatal(err)
		}
		call("GET", conditionURL, nil, studentCookie, 404)
		call("GET", base+"/files/"+retained.Files[1].ID, nil, tutorCookie, 404)
		current := decodeAssignment(call("GET", base, nil, studentCookie, 200))
		if len(current.Files) != 0 || current.SubmissionRevision != retained.SubmissionRevision {
			t.Fatalf("blocked relationship exposed attachments: %+v", current)
		}
		call("POST", base+"/submit", submission("", retained.SubmissionRevision), studentCookie, 404)
	})

	if _, err = pool.Exec(ctx, `update assignment_submissions set submission_revision=0 where assignment_id=$1`, assignment.ID); err == nil {
		t.Fatal("database accepted a nonpositive submission revision")
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("nonpositive revision error: %v", err)
		}
	}
}
