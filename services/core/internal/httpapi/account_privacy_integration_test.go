package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/objectstorage"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestAccountExportPostgres(t *testing.T) {
	st, db := privacyPostgres(t)
	ctx := t.Context()
	tutor, tutorSession := privacyUser(t, st, domain.RoleTutor)
	student, studentSession := privacyUser(t, st, domain.RoleStudent)
	guardian, guardianSession := privacyUser(t, st, domain.RoleStudent)
	otherGuardian, otherSession := privacyUser(t, st, domain.RoleStudent)
	_, invitation, err := st.CreateInvitation(ctx, tutor, student.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	relation, err := st.AcceptInvitation(ctx, student, invitation)
	if err != nil {
		t.Fatal(err)
	}
	conversations, err := st.ListConversations(ctx, student)
	if err != nil || len(conversations) != 1 {
		t.Fatalf("conversation fixture: %v %v", conversations, err)
	}
	conv := conversations[0].ID
	chat, err := st.UploadChatFile(ctx, student, conv, "student-export.txt", []byte("student attachment"), privacyID(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendChatMessage(ctx, student, conv, domain.MessageInput{Body: "Student-authored message", FileID: chat.ID}, privacyID(t)); err != nil {
		t.Fatal(err)
	}
	foreignChat, err := st.UploadChatFile(ctx, tutor, conv, "tutor-export.txt", []byte("tutor attachment"), privacyID(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendChatMessage(ctx, tutor, conv, domain.MessageInput{Body: "Tutor-private message", FileID: foreignChat.ID}, privacyID(t)); err != nil {
		t.Fatal(err)
	}

	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	assignment, err := st.CreateAssignment(ctx, tutor, student.ID, "Own study history", "Math", "Export",
		"Tutor-authored problem", time.Now().Add(time.Hour), 10,
		store.AssignmentFileInput{Filename: "tutor-condition.png", Data: imageBytes.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SubmitAssignmentAtRevision(ctx, student, assignment.ID, "Student-owned answer", 0,
		store.AssignmentFileInput{Filename: "student-submission.png", Data: imageBytes.Bytes()}); err != nil {
		t.Fatal(err)
	}
	course, err := st.CreateCourse(ctx, tutor, domain.CourseInput{Title: "Export lesson course", Track: "school",
		GradeMin: 5, GradeMax: 7, Difficulty: 1, Visibility: "linked_students"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PublishCourse(ctx, tutor, course.ID); err != nil {
		t.Fatal(err)
	}
	topic, err := st.CreateTopic(ctx, tutor, course.ID, domain.TopicInput{Title: "Export history"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PublishTopic(ctx, tutor, topic.ID); err != nil {
		t.Fatal(err)
	}
	lesson, err := st.CreateLearningLesson(ctx, tutor, course.ID, domain.LearningLessonInput{Title: "Export private lesson", TopicID: topic.ID,
		Content: "Tutor's private material", Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PublishLearningLesson(ctx, tutor, lesson.ID); err != nil {
		t.Fatal(err)
	}
	state, err := st.StartLearning(ctx, student, lesson.ID, domain.LearningStartInput{RequestID: privacyID(t), Mode: "exam"})
	if err != nil {
		t.Fatal(err)
	}
	payments := make([]string, 0, 2)
	for _, parent := range []domain.User{guardian, otherGuardian} {
		_, token, err := st.CreateGuardianInvitation(ctx, student, domain.GuardianInviteInput{GuardianEmail: parent.Email, ConfirmShare: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.GuardianInvitation(ctx, parent, token, true); err != nil {
			t.Fatal(err)
		}
		id := privacyID(t)
		if _, err := db.Exec(ctx, "insert into family_lesson_payments(id,relation_id,guardian_id,request_id,lessons,price_kopecks,receipt_type,receipt_hash,receipt_image) values($1,$2,$3,$1,1,1000,'image/png',digest($1::uuid::text,'sha256'),$4)", id, relation.ID, parent.ID, imageBytes.Bytes()); err != nil {
			t.Fatal(err)
		}
		payments = append(payments, id)
	}

	lessonID := privacyID(t)
	if _, err := db.Exec(ctx, `insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,starts_at,ends_at,status,created_by)
		values($1,$2,$3,$4,$5,'Family-visible completed fixture',now()-interval '2 hours',now()-interval '1 hour','completed',$4)`,
		lessonID, tutor.OrganizationID, relation.ID, tutor.ID, student.ID); err != nil {
		t.Fatal(err)
	}

	handler := NewServer(config.Config{RequestBodyLimitByte: 1 << 20},
		slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{})
	call := func(session, method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		if session != "" {
			r.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: session})
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d, want %d, body=%s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	reportPath := "/api/v1/family/children/" + student.ID
	report := call(guardianSession, http.MethodGet, reportPath, "", 200).Body.String()
	if !strings.Contains(report, lessonID) || !strings.Contains(report, "Family-visible completed fixture") ||
		strings.Contains(report, "Student-authored message") {
		t.Fatal("family report did not preserve the boundary between the lesson calendar and private chat")
	}
	const exportPath = "/api/v1/account/export-profile"
	call("", http.MethodGet, exportPath, "", 401)
	studentExport := call(studentSession, http.MethodGet, exportPath, "", 200)
	if studentExport.Header().Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(studentExport.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("missing private export headers")
	}
	own := studentExport.Body.String()
	for _, want := range []string{student.Email, "Student-authored message", "student-export.txt", "Student-owned answer", "student-submission.png", state.Attempt.ID} {
		if !strings.Contains(own, want) {
			t.Fatalf("missing %q in own export", want)
		}
	}
	for _, unwanted := range []string{tutor.Email, "Tutor-private message", "tutor-export.txt", "Tutor-authored problem",
		"tutor-condition.png", "receipt_image", "object_key", "token_hash", "password_hash", tutorSession, "Tutor's private material", "correct_exercises"} {
		if strings.Contains(own, unwanted) {
			t.Fatalf("unexpected %q in student export", unwanted)
		}
	}
	tutorExport := call(tutorSession, http.MethodGet, exportPath, "", 200).Body.String()
	if !strings.Contains(tutorExport, "tutor-condition.png") || strings.Contains(tutorExport, "Student-owned answer") {
		t.Fatal("teacher export did not enforce ownership of assignment material and answers")
	}
	chatPath := "/api/v1/messages/conversations/" + conv + "/files/" + chat.ID
	call(studentSession, http.MethodGet, chatPath, "", 200)
	call(otherSession, http.MethodGet, chatPath, "", 404)

	reauth := "/api/v1/family/billing/reauthenticate"
	receiptPath := "/api/v1/family/payments/" + payments[0] + "/receipt"
	call(guardianSession, http.MethodGet, receiptPath, "", 403)
	if before := call(guardianSession, http.MethodGet, exportPath, "", 200).Body.String(); strings.Contains(before, payments[0]) {
		t.Fatal("receipt appeared without billing reauthentication")
	}
	call(guardianSession, http.MethodPost, reauth, "{\"password\":\"PrivacyFixture123!\"}", 204)
	call(otherSession, http.MethodPost, reauth, "{\"password\":\"PrivacyFixture123!\"}", 204)
	guardedExport := call(guardianSession, http.MethodGet, exportPath, "", 200).Body.String()
	if !strings.Contains(guardedExport, receiptPath) || strings.Contains(guardedExport, payments[1]) {
		t.Fatal("receipt ownership was not enforced in export")
	}
	call(guardianSession, http.MethodGet, receiptPath, "", 200)
	call(otherSession, http.MethodGet, receiptPath, "", 404)
	if _, err := db.Exec(ctx, `update sessions set family_billing_verified_at=now()-interval '6 minutes'
		where token_hash=$1`, platform.TokenHash(guardianSession)); err != nil {
		t.Fatal(err)
	}
	call(guardianSession, http.MethodGet, receiptPath, "", 403)
	if expired := call(guardianSession, http.MethodGet, exportPath, "", 200).Body.String(); strings.Contains(expired, receiptPath) {
		t.Fatal("receipt appeared after billing confirmation expired")
	}
	call(guardianSession, http.MethodPost, reauth, "{\"password\":\"PrivacyFixture123!\"}", 204)

	if err := st.EndRelation(ctx, tutor, relation.ID); err != nil {
		t.Fatal(err)
	}
	ended := call(studentSession, http.MethodGet, exportPath, "", 200).Body.String()
	if strings.Contains(ended, "Student-authored message") || strings.Contains(ended, "student-export.txt") ||
		strings.Contains(ended, "student-submission.png") || strings.Contains(ended, state.Attempt.ID) || !strings.Contains(ended, "Student-owned answer") {
		t.Fatal("export did not follow the existing relationship history policy")
	}
	if after := call(guardianSession, http.MethodGet, exportPath, "", 200).Body.String(); strings.Contains(after, receiptPath) {
		t.Fatal("receipt remained in export after relationship ended")
	}
	call(studentSession, http.MethodGet, chatPath, "", 404)
	call(guardianSession, http.MethodGet, receiptPath, "", 404)
	var audited int
	if err := db.QueryRow(ctx, "select count(*) from audit_events where actor_id=$1 and action='account.data_exported' and metadata='{}'::jsonb", student.ID).Scan(&audited); err != nil || audited != 2 {
		t.Fatalf("minimal audit: %d %v", audited, err)
	}
	var parsed struct {
		Format int
	}
	if err := json.Unmarshal(studentExport.Body.Bytes(), &parsed); err != nil || parsed.Format != 2 {
		t.Fatalf("download format: %v %v", parsed, err)
	}
}

func TestApprovedAccountErasurePostgres(t *testing.T) {
	st, db := privacyPostgres(t)
	ctx := t.Context()
	subject, session := privacyUser(t, st, domain.RoleTutor)
	unrelated, unrelatedSession := privacyUser(t, st, domain.RoleStudent)
	if _, err := st.ProcessApprovedAccountDeletion(ctx, unrelated.ID, "synthetic-v1"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("process without a request: %v", err)
	}
	if err := st.RequestAccountDeletion(ctx, subject); err != nil {
		t.Fatal(err)
	}

	requested, err := st.AccountDeletionRequestedAt(ctx, subject)
	if err != nil || requested == nil {
		t.Fatalf("deletion request timestamp: %v, %v", requested, err)
	}
	if err := st.RequestAccountDeletion(ctx, subject); err != nil {
		t.Fatal(err)
	}
	repeated, err := st.AccountDeletionRequestedAt(ctx, subject)
	if err != nil || repeated == nil || !requested.Equal(*repeated) {
		t.Fatalf("deletion request retry changed the timestamp: %v, %v", repeated, err)
	}
	const verificationToken = "synthetic-token-for-approved-erasure"
	if _, err := db.Exec(ctx, `insert into email_verification_tokens(user_id,email,token_hash)
		values ($1,$2,$3)`, subject.ID, subject.Email, platform.TokenHash(verificationToken)); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := db.QueryRow(ctx, `insert into learning_telegram_events(kind,entity_id,version,scheduled_for)
		values ('assignment_due',$1,1,now()) returning id`, privacyID(t)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"learning_telegram_deliveries", "learning_vk_deliveries"} {
		if _, err := db.Exec(ctx, `insert into `+table+`(event_id,recipient_id,connected_at,scheduled_for)
			values ($1,$2,now(),now()),($1,$3,now(),now())`, eventID, subject.ID, unrelated.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `update student_profiles set guardian_email=$1 where user_id=$2`, subject.Email, unrelated.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `insert into tutor_application_telegram_connections(organization_id,recipient_email,chat_id) values ($1,$2,123)`,
		subject.OrganizationID, subject.Email); err != nil {
		t.Fatal(err)
	}
	var applicationID string
	if err := db.QueryRow(ctx, `insert into tutor_applications(organization_id,recipient_email,name,contact,goal,telegram_chat_id,telegram_available_at)
		values ($1,$2,'Applicant','applicant@example.test','school',123,clock_timestamp()) returning id::text`,
		subject.OrganizationID, subject.Email).Scan(&applicationID); err != nil {
		t.Fatal(err)
	}
	entry, err := st.ProcessApprovedAccountDeletion(ctx, subject.ID, "synthetic-v1")
	if err != nil {
		t.Fatal(err)
	}
	retry, err := st.ProcessApprovedAccountDeletion(ctx, subject.ID, "synthetic-v1")
	if err != nil || !retry.AppliedAt.Equal(entry.AppliedAt) {
		t.Fatalf("approval retry changed the record: %v %v", retry, err)
	}
	if err := st.ReplayAccountErasures(ctx, []domain.AccountErasure{entry, entry}); err != nil {
		t.Fatal(err)
	}

	conflicting := entry
	conflicting.PolicyVersion = "conflicting-fixture"
	if err := st.ReplayAccountErasures(ctx, []domain.AccountErasure{conflicting}); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("conflicting ledger entry: %v", err)
	}
	if err := st.VerifyEmail(ctx, subject, verificationToken); !errors.Is(err, apperr.ErrBadRequest) {
		t.Fatalf("old email token after approved erasure: %v", err)
	}
	for _, table := range []string{"learning_telegram_deliveries", "learning_vk_deliveries"} {
		var erasedJobs, unrelatedJobs int
		if err := db.QueryRow(ctx, `select count(*) filter(where recipient_id=$2),
			count(*) filter(where recipient_id=$3) from `+table+` where event_id=$1`,
			eventID, subject.ID, unrelated.ID).Scan(&erasedJobs, &unrelatedJobs); err != nil || erasedJobs != 0 || unrelatedJobs != 1 {
			t.Fatalf("delivery queue %s: erased=%d unrelated=%d error=%v", table, erasedJobs, unrelatedJobs, err)
		}
	}
	var name, email string
	var sessions, audits int
	if err := db.QueryRow(ctx, "select display_name,email,(select count(*) from sessions where user_id=$1),(select count(*) from audit_events where resource_id=$1 and action in ('account.deletion_requested','account.deletion_processed') and metadata='{}'::jsonb) from users where id=$1", subject.ID).Scan(&name, &email, &sessions, &audits); err != nil {
		t.Fatal(err)
	}
	if name != "Удалённый аккаунт" || email != "erased."+subject.ID+"@account.invalid" || sessions != 0 || audits != 2 {
		t.Fatalf("account data, session revocation or audit differs: %q %q %d %d", name, email, sessions, audits)
	}
	if _, err := st.CreateSession(ctx, subject, "fixture", "127.0.0.1"); err == nil {
		t.Fatal("erased account can still be issued a session")
	}
	var detached bool
	if err := db.QueryRow(ctx, `select recipient_email=$2 and contact='applicant@example.test' and telegram_chat_id is null
		and telegram_available_at is null and not telegram_waiting_for_chat
		and not exists(select 1 from tutor_application_telegram_connections where organization_id=$3 and recipient_email=$4)
		and (select guardian_email='' from student_profiles where user_id=$5)
		from tutor_applications where id=$1`, applicationID, email, subject.OrganizationID, subject.Email, unrelated.ID).Scan(&detached); err != nil || !detached {
		t.Fatalf("routing or contact anonymization was incomplete: %v (%v)", detached, err)
	}
	if _, _, err := st.LoginUser(ctx, subject.Email, "PrivacyFixture123!", "test", "127.0.0.1"); !errors.Is(err, apperr.ErrUnauthorized) {
		t.Fatalf("erased account can still log in: %v", err)
	}
	handler := NewServer(config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{})
	for _, check := range []struct {
		token string
		code  int
	}{{session, 401}, {unrelatedSession, 200}} {
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/me", nil)
		r.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: check.token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != check.code {
			t.Fatalf("session after approved erasure: %d, want %d", w.Code, check.code)
		}
	}

	// Model an account present in an older snapshot, before its request even existed.
	preRequest, _ := privacyUser(t, st, domain.RoleStudent)
	entry.UserID = preRequest.ID
	if err := st.ReplayAccountErasures(ctx, []domain.AccountErasure{entry}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.LoginUser(ctx, preRequest.Email, "PrivacyFixture123!", "test", "127.0.0.1"); !errors.Is(err, apperr.ErrUnauthorized) {
		t.Fatalf("old restored account can still log in: %v", err)
	}
}

func privacyPostgres(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := store.Migrate(t.Context(), db, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	objects, err := objectstorage.NewFilesystem(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = objects.Close() })
	return store.NewWithPDF(db, objects, nil), db
}

func privacyID(t *testing.T) string {
	t.Helper()
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func privacyUser(t *testing.T, st *store.Store, role domain.Role) (domain.User, string) {
	t.Helper()
	user, session, err := st.RegisterUser(t.Context(), privacyID(t)+"@example.test", "Privacy fixture", "PrivacyFixture123!", role, "Fixture", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return user, session
}

func TestInvitationAuditUsesOnlyIdentifiersPostgres(t *testing.T) {
	st, db := privacyPostgres(t)
	ctx := t.Context()
	tutor, _ := privacyUser(t, st, domain.RoleTutor)
	student, _ := privacyUser(t, st, domain.RoleStudent)
	inv, _, err := st.CreateInvitation(ctx, tutor, student.Email, student.DisplayName)
	if err != nil {
		t.Fatal(err)
	}
	var total, minimal int
	err = db.QueryRow(ctx, `select count(*), count(*) filter (where actor_id=$2 and organization_id=$3 and metadata='{}'::jsonb)
		from audit_events where action='invitation.created' and resource_type='invitation' and resource_id=$1`,
		inv.ID, tutor.ID, tutor.OrganizationID).Scan(&total, &minimal)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || minimal != 1 {
		t.Fatal("expected a single invitation event with identifiers and no personal metadata")
	}
}
