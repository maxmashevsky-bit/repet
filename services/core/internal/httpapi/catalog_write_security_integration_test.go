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
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestCatalogWriteSecurityPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; requires a disposable PostgreSQL database")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.Migrate(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	id := func() string {
		t.Helper()
		value, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	register := func(role domain.Role) (domain.User, *http.Cookie) {
		t.Helper()
		user, _, err := st.RegisterUser(ctx, id()+"@example.test", "Catalog security", "Password123!", role, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		token, err := st.CreateSession(ctx, user, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return user, &http.Cookie{Name: store.SessionCookieName, Value: token}
	}
	tutor, owner := register(domain.RoleTutor)
	_, peer := register(domain.RoleTutor)
	_, student := register(domain.RoleStudent)
	foreignOrg, foreignID := id(), id()
	if _, err := pool.Exec(ctx, `insert into organizations(id,name) values($1,'Catalog security foreign')`, foreignOrg); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into users(id,organization_id,email,display_name,role) values($1,$2,$3,'Foreign author','tutor')`, foreignID, foreignOrg, id()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	foreignUser, err := st.GetUser(ctx, foreignID)
	if err != nil {
		t.Fatal(err)
	}
	foreignToken, err := st.CreateSession(ctx, foreignUser, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	foreign := &http.Cookie{Name: store.SessionCookieName, Value: foreignToken}
	course, err := st.CreateCourse(ctx, tutor, domain.CourseInput{Title: "Catalog guards", Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := st.CreateTopic(ctx, tutor, course.ID, domain.TopicInput{Title: "Security"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetCourseStatus(ctx, tutor, course.ID, "published"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetTopicStatus(ctx, tutor, topic.ID, "published"); err != nil {
		t.Fatal(err)
	}
	lessonInput := domain.LearningLessonInput{TopicID: topic.ID, Title: "Original", Content: "Original content", Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1}
	lesson, err := st.CreateLearningLesson(ctx, tutor, course.ID, lessonInput)
	if err != nil || lesson.DraftRevision != 1 {
		t.Fatalf("create lesson revision: %+v %v", lesson, err)
	}
	server := httptest.NewServer(NewServer(config.Config{RequestBodyLimitByte: 1 << 20}, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{Enabled: false}))
	t.Cleanup(server.Close)
	client := server.Client()
	lp := "/api/v1/catalog/lessons/" + lesson.ID
	request := func(method, path string, body any, nonce string, cookie *http.Cookie) (int, []byte) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if nonce != "" {
			req.Header.Set("Idempotency-Key", nonce)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err = io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, data
	}
	call := func(method, path string, body any, nonce string, cookie *http.Cookie, want int, result any) []byte {
		t.Helper()
		status, data := request(method, path, body, nonce, cookie)
		if status != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, status, want, data)
		}
		if result != nil {
			if err := json.Unmarshal(data, result); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	withRevision := func(input any, revision int) map[string]any {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		body["expected_revision"] = revision
		return body
	}
	exInput := domain.ExerciseInput{Kind: "text", Prompt: "Original question", Difficulty: 1, AnswerKey: domain.AnswerKeyInput{Answer: "PRIVATE_CATALOG_KEY", Explanation: "PRIVATE_CATALOG_EXPLANATION"}}
	for _, path := range []string{lp, lp + "/publish", lp + "/exercises"} {
		method, input := "POST", any(exInput)
		if path == lp {
			method, input = "PUT", lessonInput
		}
		if path == lp+"/publish" {
			input = map[string]any{}
		}
		call(method, path, input, "", owner, 400, nil)
	}
	nonce := id()
	createBody := withRevision(exInput, 1)
	var original domain.Exercise
	data := call("POST", lp+"/exercises", createBody, nonce, owner, 201, &original)
	assertNoCatalogKeys(t, data, exInput.AnswerKey.Answer, exInput.AnswerKey.Explanation)
	if original.DraftRevision != 2 {
		t.Fatalf("exercise write revision: %+v", original)
	}
	var replay domain.Exercise
	call("POST", lp+"/exercises", createBody, nonce, owner, 201, &replay)
	if !reflect.DeepEqual(original, replay) {
		t.Fatalf("lost response retry changed result: %+v %+v", original, replay)
	}
	changed := exInput
	changed.Prompt = "Changed question"
	call("POST", lp+"/exercises", withRevision(changed, 1), nonce, owner, 409, nil)
	changed.Prompt = "" // Even an invalid different payload cannot reuse a committed nonce.
	call("POST", lp+"/exercises", withRevision(changed, 1), nonce, owner, 409, nil)
	call("POST", lp+"/exercises", withRevision(exInput, 2), nonce, owner, 409, nil)
	ep := lp + "/exercises/" + original.ID
	call("PUT", ep, exInput, "", owner, 400, nil)
	changed.Prompt = "Updated after creation"
	var updated domain.Exercise
	call("PUT", ep, withRevision(changed, 2), "", owner, 200, &updated)
	call("POST", lp+"/exercises", createBody, nonce, owner, 201, &replay)
	if !reflect.DeepEqual(original, replay) {
		t.Fatal("replay returned current exercise instead of original response")
	}
	call("POST", lp+"/exercises", createBody, id(), owner, 409, nil)
	var current domain.LearningLesson
	call("GET", lp, nil, "", owner, 200, &current)
	if current.DraftRevision != 3 || len(current.Version.Exercises) != 1 || current.Version.Exercises[0].Prompt != changed.Prompt {
		t.Fatalf("retry duplicated/reverted exercise: %+v", current)
	}
	for _, test := range []struct {
		cookie *http.Cookie
		want   int
	}{{peer, 404}, {foreign, 404}, {student, 403}} {
		call("POST", lp+"/exercises", createBody, nonce, test.cookie, test.want, nil)
		call("PUT", lp, withRevision(lessonInput, 3), "", test.cookie, test.want, nil)
		call("PUT", ep, withRevision(exInput, 3), "", test.cookie, test.want, nil)
		call("POST", lp+"/publish", map[string]any{"expected_revision": 3}, "", test.cookie, test.want, nil)
	}
	call("PUT", lp+"/exercises/"+id(), withRevision(exInput, 3), "", owner, 404, nil)
	call("PUT", lp, withRevision(lessonInput, 1), "", owner, 409, nil)
	call("PUT", ep, withRevision(exInput, 2), "", owner, 409, nil)
	call("POST", lp+"/publish", map[string]any{"expected_revision": 2}, "", owner, 409, nil)
	lessonInput.Content = "First publication"
	call("PUT", lp, withRevision(lessonInput, 3), "", owner, 200, &current)
	if current.DraftRevision != 4 {
		t.Fatalf("failed writes changed revision: %+v", current)
	}
	var published domain.LearningLesson
	call("POST", lp+"/publish", map[string]any{"expected_revision": 4}, "", owner, 200, &published)
	if published.DraftRevision != 4 || published.Version.Number != 1 {
		t.Fatalf("publish changed draft/PDF review revision: %+v", published)
	}
	lessonInput.Content = "Second publication"
	call("PUT", lp, withRevision(lessonInput, 4), "", owner, 200, &current)
	call("POST", lp+"/publish", map[string]any{"expected_revision": 4}, "", owner, 409, nil)
	var snapshot domain.LearningLesson
	call("GET", lp+"/versions/1", nil, "", owner, 200, &snapshot)
	if !reflect.DeepEqual(snapshot.Version, published.Version) {
		t.Fatal("CAS editing mutated immutable publication")
	}
	call("POST", lp+"/publish", map[string]any{"expected_revision": 5}, "", owner, 200, &current)
	if current.Version.Number != 2 {
		t.Fatal("stale publish created a version")
	}
	// Two identical in-flight POSTs serialize on the course lock and commit once.
	concurrentBody, concurrentNonce := withRevision(exInput, 5), id()
	var statuses [2]int
	var responses [2][]byte
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			statuses[i], responses[i] = request("POST", lp+"/exercises", concurrentBody, concurrentNonce, owner)
		}(i)
	}
	wg.Wait()
	if statuses != [2]int{201, 201} {
		t.Fatalf("concurrent replay: %v %s %s", statuses, responses[0], responses[1])
	}
	var a, b domain.Exercise
	if err := json.Unmarshal(responses[0], &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(responses[1], &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || a.DraftRevision != 6 {
		t.Fatalf("concurrent POST duplicated: %+v %+v", a, b)
	}
	// A body nonce has the same durable semantics as the header.
	bodyNonce := withRevision(exInput, 6)
	bodyNonce["request_nonce"] = id()
	call("POST", lp+"/exercises", bodyNonce, "", owner, 201, &a)
	call("POST", lp+"/exercises", bodyNonce, "", owner, 201, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("body nonce replay mismatch")
	}
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			statuses[i], responses[i] = request("PUT", lp, withRevision(lessonInput, 7), "", owner)
		}(i)
	}
	wg.Wait()
	if !(statuses[0] == 200 && statuses[1] == 409 || statuses[1] == 200 && statuses[0] == 409) {
		t.Fatalf("concurrent CAS lost an edit: %v %s %s", statuses, responses[0], responses[1])
	}
	call("GET", lp, nil, "", owner, 200, &current)
	if current.DraftRevision != 8 || len(current.Version.Exercises) != 3 {
		t.Fatalf("write count/revision mismatch: %+v", current)
	}
}
