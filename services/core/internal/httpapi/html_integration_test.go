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
)

func TestHTMLLessonsPostgres(t *testing.T) {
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
	cfg := config.Config{RequestBodyLimitByte: 1 << 20, CORSAllowedOrigins: []string{"http://app.test"}, HTMLPreviewPublicURL: "http://html.localhost:8081"}
	app := httptest.NewServer(NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{}))
	defer app.Close()
	preview := httptest.NewServer(NewHTMLPreviewServer(cfg, st))
	defer preview.Close()
	id := func() string {
		v, e := platform.NewUUID()
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	register := func(role domain.Role) (domain.User, *http.Cookie) {
		u, token, e := st.RegisterUser(t.Context(), id()+"@example.test", "HTML test", "password123", role, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		return u, &http.Cookie{Name: store.SessionCookieName, Value: token}
	}
	tutor, tc := register(domain.RoleTutor)
	student, sc := register(domain.RoleStudent)
	_, peer := register(domain.RoleStudent)
	_, other := register(domain.RoleTutor)
	inv, token, err := st.CreateInvitation(t.Context(), tutor, student.Email, "Student")
	_ = inv
	if err != nil {
		t.Fatal(err)
	}
	rel, err := st.AcceptInvitation(t.Context(), student, token)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, input any, cookie *http.Cookie, want int) []byte {
		t.Helper()
		data, e := json.Marshal(input)
		if e != nil {
			t.Fatal(e)
		}
		r, e := http.NewRequestWithContext(t.Context(), method, app.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		res, e := app.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, e := io.ReadAll(res.Body)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, res.StatusCode, want, body)
		}
		return body
	}
	decode := func(data []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	var course domain.Course
	decode(call("POST", "/api/v1/catalog/courses", domain.CourseInput{Title: "HTML course", Track: "school", GradeMin: 1, GradeMax: 11, Difficulty: 1, Visibility: "linked_students"}, tc, 201), &course)
	var topic domain.Topic
	decode(call("POST", "/api/v1/catalog/courses/"+course.ID+"/topics", domain.TopicInput{Title: "HTML topic"}, tc, 201), &topic)
	source := `<!doctype html><html lang="ru"><head><title>Сложение HTML</title></head><body><h1>5 + 2</h1><button onclick="this.textContent='7'">Решить</button><script>const PRIVATE_LEGACY_KEY=7;</script></body></html>`
	in := domain.HTMLImportInput{RequestID: id(), CourseID: course.ID, TopicID: topic.ID, Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1, Filename: "lesson.html", Source: source, RightsStatus: "own"}
	call("GET", "/api/v1/html-lessons", nil, nil, 401)
	call("POST", "/api/v1/html-lessons", in, sc, 403)
	var lesson domain.HTMLLesson
	payload := call("POST", "/api/v1/html-lessons", in, tc, 201)
	decode(payload, &lesson)
	if strings.Contains(string(payload), "PRIVATE_LEGACY_KEY") || lesson.Version.Title != "Сложение HTML" || lesson.Version.Number != 1 {
		t.Fatal("metadata/source leak", string(payload))
	}
	lp := "/api/v1/html-lessons/" + lesson.ID
	v1 := lesson.Version.ID
	var again domain.HTMLLesson
	decode(call("POST", "/api/v1/html-lessons", in, tc, 201), &again)
	if again.ID != lesson.ID || again.Version.ID != v1 {
		t.Fatal("upload replay")
	}
	call("GET", lp, nil, sc, 404)
	call("GET", lp, nil, other, 404)
	call("POST", lp+"/publish", htmlVersionAction{v1}, tc, 422)
	call("POST", "/api/v1/catalog/courses/"+course.ID+"/publish", map[string]any{}, tc, 200)
	call("POST", "/api/v1/catalog/topics/"+topic.ID+"/publish", map[string]any{}, tc, 200)
	call("POST", lp+"/publish", htmlVersionAction{v1}, tc, 200)
	call("GET", lp, nil, sc, 200)
	call("GET", lp, nil, peer, 404)
	call("GET", lp+"/source?version_id="+v1, nil, sc, 403)
	var original map[string]string
	decode(call("GET", lp+"/source?version_id="+v1, nil, tc, 200), &original)
	if original["source"] != source {
		t.Fatal("source changed")
	}
	var grant struct {
		URL string `json:"url"`
	}
	decode(call("POST", lp+"/preview", map[string]string{"version_id": v1}, sc, 200), &grant)
	issuePreview := func(cookie *http.Cookie, status int, input map[string]string) string {
		t.Helper()
		response := call("POST", lp+"/preview", input, cookie, status)
		if status != http.StatusOK {
			return ""
		}
		var issued struct{ URL string }
		decode(response, &issued)
		return issued.URL
	}
	checkPreview := func(link string, status int) {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, link, nil)
		w := httptest.NewRecorder()
		NewHTMLPreviewServer(cfg, st).ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("preview status %d, want %d", w.Code, status)
		}
	}
	otherSession := func() *http.Cookie {
		t.Helper()
		token, err := st.CreateSession(t.Context(), student, "test browser", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: store.SessionCookieName, Value: token}
	}
	parsed, _ := url.Parse(grant.URL)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", preview.URL+parsed.Path, nil)
	req.Host = "html.localhost:8081"
	res, err := preview.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != source {
		t.Fatal("preview source", res.StatusCode)
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "sandbox allow-scripts") || strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "connect-src 'none'") || res.Header.Get("Set-Cookie") != "" {
		t.Fatal("unsafe preview headers", csp)
	}
	res, err = app.Client().Get(app.URL + parsed.Path)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatal("HTML exposed on app origin")
	}
	previewInput := map[string]string{"version_id": v1}
	issuePreview(peer, http.StatusNotFound, previewInput)
	tutorGrant := issuePreview(tc, http.StatusOK, previewInput)
	checkPreview(tutorGrant, http.StatusOK)
	enforceMFA := cfg
	enforceMFA.RequirePrivilegedMFA = true
	mfaResponse := httptest.NewRecorder()
	NewHTMLPreviewServer(enforceMFA, st).ServeHTTP(mfaResponse, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tutorGrant, nil))
	if mfaResponse.Code != http.StatusNotFound {
		t.Fatal("preview allowed a privileged session missing required MFA")
	}
	explicitlyRevoked := otherSession()
	secondGrant := issuePreview(explicitlyRevoked, http.StatusOK, previewInput)
	checkPreview(secondGrant, http.StatusOK)
	var sessionID string
	if err := pool.QueryRow(t.Context(), `select id::text from sessions where token_hash=$1`, platform.TokenHash(explicitlyRevoked.Value)).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	call(http.MethodDelete, "/api/v1/auth/sessions/"+sessionID, nil, peer, http.StatusNotFound)
	checkPreview(secondGrant, http.StatusOK)
	call(http.MethodDelete, "/api/v1/auth/sessions/"+sessionID, nil, sc, http.StatusOK)
	checkPreview(secondGrant, http.StatusNotFound)
	checkPreview(grant.URL, http.StatusOK)
	issuePreview(explicitlyRevoked, http.StatusUnauthorized, previewInput)
	loggedOut := otherSession()
	logoutGrant := issuePreview(loggedOut, http.StatusOK, previewInput)
	checkPreview(logoutGrant, http.StatusOK)
	call(http.MethodPost, "/api/v1/auth/logout", nil, loggedOut, http.StatusOK)
	checkPreview(logoutGrant, http.StatusNotFound)
	expiredSession := otherSession()
	expiredGrant := issuePreview(expiredSession, http.StatusOK, previewInput)
	if _, err := pool.Exec(t.Context(), `update sessions set expires_at=statement_timestamp()-interval '1 second' where token_hash=$1`, platform.TokenHash(expiredSession.Value)); err != nil {
		t.Fatal(err)
	}
	checkPreview(expiredGrant, http.StatusNotFound)
	checkPreview(grant.URL, http.StatusOK)
	var assignment domain.Assignment
	assign := domain.HTMLAssignInput{RequestID: id(), StudentID: student.ID, DueAt: time.Now().Add(24 * time.Hour)}
	decode(call("POST", lp+"/assign", assign, tc, 201), &assignment)
	if assignment.HTML == nil || assignment.HTML.VersionID != v1 {
		t.Fatal("assignment snapshot")
	}
	var replay domain.Assignment
	decode(call("POST", lp+"/assign", assign, tc, 201), &replay)
	if replay.ID != assignment.ID {
		t.Fatal("assign replay")
	}
	call("GET", "/api/v1/assignments/"+assignment.ID, nil, peer, 404)
	call("GET", "/api/v1/assignments/"+assignment.ID, nil, other, 404)
	in.RequestID = id()
	in.Source = strings.ReplaceAll(source, "5 + 2", "8 + 1")
	in.Title = "Изменённый HTML"
	decode(call("POST", lp+"/versions", in, tc, 201), &lesson)
	if lesson.Version.Number != 2 {
		t.Fatal("version")
	}
	decode(call("GET", lp, nil, sc, 200), &again)
	if again.Version.ID != v1 {
		t.Fatal("draft overwrote publication")
	}
	if _, err = pool.Exec(t.Context(), `update html_lesson_versions set source='changed' where id=$1`, v1); err == nil {
		t.Fatal("mutable source")
	}
	call("POST", lp+"/publish", htmlVersionAction{lesson.Version.ID}, tc, 200)
	var pinned domain.HTMLLesson
	decode(call("GET", lp+"?assignment_id="+assignment.ID, nil, sc, 200), &pinned)
	if pinned.Version.ID != v1 {
		t.Fatal("assignment changed after publish")
	}
	call("POST", lp+"/archive", map[string]any{}, tc, 200)
	call("GET", lp, nil, sc, 404)
	call("GET", lp+"?assignment_id="+assignment.ID, nil, sc, 200)
	assignmentGrant := issuePreview(sc, http.StatusOK, map[string]string{"assignment_id": assignment.ID, "version_id": v1})
	checkPreview(assignmentGrant, http.StatusOK)
	var converted domain.LearningLesson
	decode(call("POST", lp+"/convert", htmlVersionAction{v1}, tc, 201), &converted)
	if converted.Status != "draft" || len(converted.Version.Exercises) != 0 || strings.Contains(converted.Version.Content, "PRIVATE_LEGACY_KEY") {
		t.Fatal("conversion trusted legacy code")
	}
	convertedPath := "/api/v1/catalog/lessons/" + converted.ID
	call("POST", convertedPath+"/publish", fixtureCatalogRevision(converted.DraftRevision), tc, 422)
	var createdExercise domain.Exercise
	decode(call("POST", convertedPath+"/exercises", fixtureExerciseWrite(domain.ExerciseInput{Kind: "numeric", Prompt: "Сколько будет 5 + 2?", Difficulty: 1, AnswerKey: domain.AnswerKeyInput{Answer: "7", Explanation: "Складываем числа."}}, converted.DraftRevision, "converted-exercise"), tc, 201), &createdExercise)
	call("POST", convertedPath+"/publish", fixtureCatalogRevision(createdExercise.DraftRevision), tc, 200)
	var native domain.LearningLesson
	decode(call("GET", "/api/v1/catalog/lessons/"+converted.ID, nil, sc, 200), &native)
	if len(native.Version.Exercises) != 1 {
		t.Fatal("converted native exercises unavailable")
	}
	submitPath := "/api/v1/assignments/" + assignment.ID + "/submit"
	call("POST", submitPath, map[string]any{"answer": "Решил самостоятельно, прошу проверить", "expected_submission_revision": assignment.SubmissionRevision}, sc, 200)
	call("POST", submitPath, map[string]any{"answer": "duplicate answer", "expected_submission_revision": assignment.SubmissionRevision}, sc, 409)
	var runs int
	if err = pool.QueryRow(t.Context(), `select count(*) from exercise_attempts where student_id=$1`, student.ID).Scan(&runs); err != nil || runs != 0 {
		t.Fatal("legacy generated trusted statistics", err)
	}

	protectedInput := in
	protectedInput.RequestID = id()
	protectedInput.Title = "Защищённая контрольная"
	protectedInput.Source = `<!doctype html><html><head><title>Приватный исходник</title></head><body><p>PRIVATE_CONTROL_SOURCE</p></body></html>`
	protectedInput.ProtectedAssessment = true
	var protected domain.HTMLLesson
	decode(call("POST", "/api/v1/html-lessons", protectedInput, tc, 201), &protected)
	if !protected.ProtectedAssessment || protected.Assessment != nil {
		t.Fatal("protected import", protected)
	}
	protectedPath := "/api/v1/html-lessons/" + protected.ID
	protectedVersion := htmlVersionAction{protected.Version.ID}
	call("GET", protectedPath, nil, sc, 404)
	call("GET", protectedPath+"/source", nil, peer, 404)
	call("POST", protectedPath+"/preview", protectedVersion, tc, 422)
	call("POST", protectedPath+"/preview", protectedVersion, sc, 404)
	call("POST", protectedPath+"/publish", protectedVersion, tc, 422)
	protectedAssign := domain.HTMLAssignInput{RequestID: id(), StudentID: student.ID, DueAt: assign.DueAt}
	call("POST", protectedPath+"/assign", protectedAssign, tc, 422)
	var control, controlReplay domain.LearningLesson
	decode(call("POST", protectedPath+"/convert", protectedVersion, tc, 201), &control)
	decode(call("POST", protectedPath+"/convert", protectedVersion, tc, 201), &controlReplay)
	if control.ID != controlReplay.ID || control.Status != "draft" || control.Version.Content != "" || len(control.Version.Exercises) != 0 {
		t.Fatal("protected conversion copied the source or was not idempotent")
	}
	call("POST", protectedPath+"/assign", protectedAssign, tc, 422)
	controlPath := "/api/v1/catalog/lessons/" + control.ID
	const teacherKey = "PRIVATE CONTROL KEY"
	var question domain.Exercise
	decode(call("POST", controlPath+"/exercises", fixtureExerciseWrite(domain.ExerciseInput{Kind: "text", Prompt: "Введите название понятия.", Difficulty: 1, AnswerKey: domain.AnswerKeyInput{Answer: teacherKey}}, control.DraftRevision, id()), tc, 201), &question)
	call("POST", controlPath+"/publish", fixtureCatalogRevision(question.DraftRevision), tc, 200)
	decode(call("GET", protectedPath, nil, tc, 200), &protected)
	if protected.Assessment == nil || protected.Assessment.LessonID != control.ID || protected.Assessment.Status != "published" {
		t.Fatal("published assessment link", protected.Assessment)
	}
	call("GET", controlPath, nil, sc, 404)
	call("GET", controlPath+"/answer-keys", nil, sc, 403)
	call("POST", "/api/v1/assignments/material", domain.MaterialAssignmentInput{RequestID: id(), StudentID: student.ID, DueAt: assign.DueAt, LessonID: control.ID, Mode: "practice"}, tc, 422)
	var controlAssignment, controlAssignmentReplay domain.Assignment
	decode(call("POST", protectedPath+"/assign", protectedAssign, tc, 201), &controlAssignment)
	decode(call("POST", protectedPath+"/assign", protectedAssign, tc, 201), &controlAssignmentReplay)
	if controlAssignment.ID != controlAssignmentReplay.ID || controlAssignment.HTML != nil || controlAssignment.Material == nil || controlAssignment.Material.Mode != "exam" {
		t.Fatal("protected assignment did not pin the server-scored exam")
	}
	controlAssignmentPath := "/api/v1/assignments/" + controlAssignment.ID
	call("GET", controlAssignmentPath+"/learning-results", nil, peer, 404)
	var controlRun domain.LearningState
	runRaw := call("POST", controlAssignmentPath+"/learning-attempt", domain.LearningActionInput{RequestID: id()}, sc, 201)
	decode(runRaw, &controlRun)
	if bytes.Contains(runRaw, []byte(teacherKey)) || bytes.Contains(runRaw, []byte("PRIVATE_CONTROL_SOURCE")) || len(controlRun.Version.Exercises) != 1 {
		t.Fatal("learner payload exposed a private source or key")
	}
	controlRunPath := controlPath + "/learning-attempts/" + controlRun.Attempt.ID
	solutionPath := controlRunPath + "/exercises/" + question.ID + "/solution"
	call("POST", controlRunPath+"/navigate", domain.LearningNavigateInput{RequestID: id(), Step: "exercise:" + question.ID}, sc, 200)
	var saved domain.ExerciseAttempt
	decode(call("POST", controlPath+"/exercises/"+question.ID+"/attempts", domain.ExerciseAttemptInput{RequestID: id(), LearningAttemptID: controlRun.Attempt.ID, VersionID: controlRun.Version.ID, Answer: answerValue(strings.ToLower(teacherKey))}, sc, 201), &saved)
	if saved.Status != "submitted" {
		t.Fatal("assessment revealed grading while active")
	}
	call("GET", solutionPath, nil, sc, 422)
	decode(call("POST", controlRunPath+"/complete", domain.LearningActionInput{RequestID: id()}, sc, 200), &controlRun)
	if controlRun.Attempt.CorrectExercises != 1 || controlRun.Answers[0].Status != "correct" {
		t.Fatal("server did not grade the private answer key")
	}
	var explanation domain.LearningSolution
	decode(call("GET", solutionPath, nil, sc, 200), &explanation)
	if explanation.Available || explanation.Text != "" {
		t.Fatal("the answer key became an automatic explanation")
	}
	var auditCount int
	if err = pool.QueryRow(t.Context(), `select count(*) from audit_events where resource_id=$1 and action='assignment.material_created'`, controlAssignment.ID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatal("protected assignment audit and replay", auditCount, err)
	}
	protectedInput.RequestID = id()
	protectedInput.Title = "Следующая защищённая контрольная"
	var nextProtected domain.HTMLLesson
	decode(call("POST", protectedPath+"/versions", protectedInput, tc, 201), &nextProtected)
	if nextProtected.Version.ID == protected.Version.ID || nextProtected.Assessment != nil {
		t.Fatal("new source inherited another version's native assessment")
	}
	decode(call("POST", protectedPath+"/assign", protectedAssign, tc, 201), &controlAssignmentReplay)
	if controlAssignmentReplay.ID != controlAssignment.ID || controlAssignmentReplay.Material.VersionID != controlAssignment.Material.VersionID {
		t.Fatal("later HTML version replaced the pinned assessment on replay")
	}

	if _, err = pool.Exec(t.Context(), `update relations set status='blocked' where id=$1`, rel.ID); err != nil {
		t.Fatal(err)
	}
	call("GET", lp+"?assignment_id="+assignment.ID, nil, sc, 404)
	call("POST", submitPath, map[string]any{"answer": "replay", "expected_submission_revision": assignment.SubmissionRevision}, sc, 404)
	checkPreview(assignmentGrant, http.StatusNotFound)
	req, _ = http.NewRequestWithContext(t.Context(), "GET", preview.URL+parsed.Path, nil)
	req.Host = "html.localhost:8081"
	res, err = preview.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatal("revoked preview still readable")
	}
	call("POST", "/api/v1/html-lessons", map[string]any{"owner_id": tutor.ID}, tc, 400)
}
