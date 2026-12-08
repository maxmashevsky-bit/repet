package store

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/telegram"
)

func postgresTestStore(t *testing.T, ctx context.Context) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"store_test_" + strings.ReplaceAll(id, "-", "")}.Sanitize()
	if _, err := admin.Exec(ctx, "create schema "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "drop schema "+schema+" cascade"); err != nil {
			t.Error(err)
		}
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	return New(pool)
}

type telegramTestMessage struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
	Markup struct {
		Keyboard [][]struct {
			Text string `json:"text"`
			URL  string `json:"url"`
		} `json:"inline_keyboard"`
	} `json:"reply_markup"`
}

func TestLearningTelegramDeliveryPostgres(t *testing.T) {
	ctx := context.Background()
	st := postgresTestStore(t, ctx)
	queue := st.telegramNotificationQueue()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := st.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	register := func(name string, role domain.Role, chatID int64) domain.User {
		t.Helper()
		u := domain.User{OrganizationID: DefaultOrganizationID, Email: name + "@example.test", Role: role}
		if err := st.db.QueryRow(ctx, `insert into users(id,organization_id,email,display_name,role,timezone)
			values(gen_random_uuid(),$1,$2,$3,$4,'Asia/Yekaterinburg') returning id::text`, u.OrganizationID, u.Email, name, role).Scan(&u.ID); err != nil {
			t.Fatal(err)
		}
		exec(`insert into learning_telegram_connections(account_id,telegram_user_id,chat_id) values($1,$2,$2)`, u.ID, chatID)
		return u
	}
	tutor := register("tutor", domain.RoleTutor, 101)
	student := register("student", domain.RoleStudent, 102)
	guardian := register("guardian", domain.RoleStudent, 103)
	var relationID string
	if err := st.db.QueryRow(ctx, `insert into relations(id,organization_id,tutor_id,student_id,status)
		values(gen_random_uuid(),$1,$2,$3,'active') returning id::text`, tutor.OrganizationID, tutor.ID, student.ID).Scan(&relationID); err != nil {
		t.Fatal(err)
	}
	exec(`insert into guardian_links(organization_id,student_id,guardian_id,guardian_email,token_hash,status,accepted_at)
		values($1,$2,$3,$4,'test-guardian-link-hash','active',clock_timestamp())`, tutor.OrganizationID, student.ID, guardian.ID, guardian.Email)

	var mu sync.Mutex
	var messages []telegramTestMessage
	statusByChat := map[int64]int{}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message telegramTestMessage
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/sendMessage") || json.NewDecoder(r.Body).Decode(&message) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		status := statusByChat[message.ChatID]
		delete(statusByChat, message.ChatID)
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"ok":false,"parameters":{"retry_after":23}}`))
			return
		}
		messages = append(messages, message)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer fixture.Close()
	setFailure := func(chat int64, status int) {
		mu.Lock()
		defer mu.Unlock()
		statusByChat[chat] = status
	}
	const site = "https://repet.example.test"
	client := telegram.NewLearningBotClient("test-only", fixture.URL, fixture.Client())
	sender := func(ctx context.Context, chatID, _ int64, message, button, target string) error {
		return client.Send(ctx, chatID, message, button, target)
	}
	expand := func() {
		t.Helper()
		if err := queue.expand(ctx, 24*time.Hour, 30*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() []learningNotificationJob {
		t.Helper()
		jobs, err := queue.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return jobs
	}
	deliver := func(jobs []learningNotificationJob) {
		t.Helper()
		for _, job := range jobs {
			if err := queue.deliver(ctx, log, sender, site, job); err != nil {
				t.Fatal(err)
			}
		}
	}
	assertButtons := func(expected map[int64]string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(messages) != len(expected) {
			t.Fatalf("Telegram response count = %d, want %d", len(messages), len(expected))
		}
		for _, message := range messages {
			path := expected[message.ChatID]
			if path == "" || len(message.Markup.Keyboard) != 1 || len(message.Markup.Keyboard[0]) != 1 ||
				message.Markup.Keyboard[0][0].URL != site+path || message.Markup.Keyboard[0][0].Text == "" ||
				strings.Contains(message.Text, "Private") || strings.Contains(message.Text, "8/10") {
				t.Fatalf("wrong Telegram destination or message template for synthetic chat %d", message.ChatID)
			}
			delete(expected, message.ChatID)
		}
		messages = nil
	}
	assign := func(due time.Time) domain.Assignment {
		t.Helper()
		assignment, err := st.CreateAssignment(ctx, tutor, student.ID, "Private assignment", "", "", "Private condition", due, 10)
		if err != nil {
			t.Fatal(err)
		}
		return assignment
	}
	assignment := assign(time.Now().Add(48 * time.Hour))
	assignmentPath := "/tasks/" + assignment.ID
	// Repeating the unchanged status must not create a duplicate event.
	exec(`update assignments set status='assigned' where id=$1`, assignment.ID)
	expand()
	expand()
	deliver(claim())
	assertButtons(map[int64]string{102: assignmentPath})

	submit := func(revision int64) {
		t.Helper()
		if _, err := st.SubmitAssignmentAtRevision(ctx, student, assignment.ID, "Private answer", revision); err != nil {
			t.Fatal(err)
		}
	}
	grade := func(revision int64, correction bool) {
		t.Helper()
		if _, err := st.GradeAssignmentAtRevision(ctx, tutor, assignment.ID, 8, "Private feedback", correction, revision); err != nil {
			t.Fatal(err)
		}
	}
	submit(0)
	expand()
	deliver(claim())
	assertButtons(map[int64]string{101: assignmentPath})
	grade(1, true)
	expand()
	deliver(claim())
	assertButtons(map[int64]string{102: assignmentPath})
	submit(1)
	expand()
	deliver(claim())
	assertButtons(map[int64]string{101: assignmentPath})
	grade(2, false)
	expand()
	deliver(claim())
	assertButtons(map[int64]string{
		102: assignmentPath, 103: "/family/" + student.ID + "?assignment=" + assignment.ID + "&view=assignments",
	})

	assignment = assign(time.Now().Add(48 * time.Hour))
	assignmentPath = "/tasks/" + assignment.ID
	submit(0)
	grade(1, false)
	expand()
	exec(`update guardian_links set status='revoked',revoked_at=clock_timestamp() where guardian_id=$1`, guardian.ID)
	exec(`insert into learning_telegram_preferences(account_id,assignments,reviews,lessons) values($1,false,true,true)`, student.ID)
	deliver(claim())
	assertButtons(map[int64]string{101: assignmentPath, 102: assignmentPath})

	start := time.Now().Add(10 * time.Minute).UTC()
	lesson, err := st.CreateLesson(ctx, tutor, relationID, "Private lesson", start, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	expand() // Old reminder has already been expanded but hasn't been sent.
	revision := 0
	newStart, newEnd := start.Add(2*time.Hour), start.Add(3*time.Hour)
	update := domain.LessonWorkflowInput{Action: "reschedule", Revision: &revision, StartsAt: &newStart, EndsAt: &newEnd}
	if _, err := st.ChangeLessonWorkflow(ctx, student, lesson.ID, update); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("student reschedule: %v", err)
	}
	moved, err := st.ChangeLessonWorkflow(ctx, tutor, lesson.ID, update)
	if err != nil || !moved.ScheduledStartAt.Equal(newStart.Truncate(time.Microsecond)) {
		// PostgreSQL returns microsecond precision on subsequent reads.
		if err != nil || !moved.ScheduledStartAt.Equal(newStart) {
			t.Fatalf("lesson reschedule: %v", err)
		}
	}
	expand()
	deliver(claim())
	zone, err := time.LoadLocation("Asia/Yekaterinburg")
	if err != nil {
		t.Fatal(err)
	}
	calendarPath := "/calendar?date=" + newStart.In(zone).Format("2006-01-02") + "&lesson=" + lesson.ID + "&view=day"
	assertButtons(map[int64]string{101: calendarPath, 102: calendarPath})
	// Make this future reminder eligible without waiting for the wall clock.
	if err := queue.expand(ctx, 24*time.Hour, 4*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeLessonWorkflow(ctx, tutor, lesson.ID,
		domain.LessonWorkflowInput{Action: "cancel", Revision: &moved.Revision}); err != nil {
		t.Fatal(err)
	}
	expand()
	deliver(claim())
	assertButtons(map[int64]string{101: calendarPath, 102: calendarPath})

	exec(`update learning_telegram_preferences set assignments=true where account_id=$1`, student.ID)
	assignment = assign(time.Now().Add(48 * time.Hour))
	expand()
	type claimResult struct {
		jobs []learningNotificationJob
		err  error
	}
	startClaims := make(chan struct{})
	claims := make(chan claimResult, 2)
	for range 2 {
		go func() {
			<-startClaims
			jobs, err := queue.claim(ctx)
			claims <- claimResult{jobs: jobs, err: err}
		}()
	}
	close(startClaims)
	var leased []learningNotificationJob
	for range 2 {
		result := <-claims
		if result.err != nil {
			t.Fatal(result.err)
		}
		leased = append(leased, result.jobs...)
	}
	if len(leased) != 1 || len(claim()) != 0 {
		t.Fatalf("two workers acquired %d leases for one delivery, want 1", len(leased))
	}
	exec(`update learning_telegram_deliveries set available_at=statement_timestamp()-interval '1 second' where id=$1`, leased[0].id)
	takenOver := claim()
	if len(takenOver) != 1 || takenOver[0].id != leased[0].id || takenOver[0].attempt != leased[0].attempt+1 {
		t.Fatal("expired lease was not reassigned to the restarted worker")
	}
	if ok, err := queue.settle(ctx, leased[0], "sent", "delivered", 0, 0); err != nil || ok {
		t.Fatalf("old worker settled the new lease: %t %v", ok, err)
	}
	setFailure(102, http.StatusTooManyRequests)
	deliver(takenOver)
	var retrySeconds float64
	if err := st.db.QueryRow(ctx, `select extract(epoch from blocked_until-statement_timestamp()) from learning_telegram_cooldown`).Scan(&retrySeconds); err != nil || retrySeconds < 22 {
		t.Fatalf("429 retry_after did not pause workers: %v %v", retrySeconds, err)
	}
	exec(`update learning_telegram_deliveries set available_at=statement_timestamp()-interval '1 second' where id=$1`, leased[0].id)
	if len(claim()) != 0 {
		t.Fatal("worker claimed a ready delivery during Telegram cooldown")
	}
	exec(`update learning_telegram_cooldown set blocked_until='-infinity'`)
	deliver(claim())
	assertButtons(map[int64]string{102: "/tasks/" + assignment.ID})

	assignment = assign(time.Now().Add(48 * time.Hour))
	expand()
	setFailure(102, http.StatusForbidden)
	deliver(claim())
	var unavailable bool
	if err := st.db.QueryRow(ctx, `select unavailable_at is not null from learning_telegram_connections where account_id=$1`, student.ID).Scan(&unavailable); err != nil || !unavailable {
		t.Fatalf("blocked Telegram channel: %t %v", unavailable, err)
	}
	submit(0)
	grade(1, false) // A Telegram failure cannot prevent a website save.
	expand()
	deliver(claim())
	assertButtons(map[int64]string{101: "/tasks/" + assignment.ID})

	stats, err := st.LearningTelegramStats(ctx)
	if err != nil || stats.Sent == 0 || stats.Skipped == 0 || stats.Failed != 1 || stats.RateLimit != 1 || stats.Retries != 1 {
		t.Fatalf("Telegram counters: %+v %v", stats, err)
	}

	enqueue := func(scheduledFor time.Time, expandedAt *time.Time) int64 {
		t.Helper()
		var id int64
		if err := st.db.QueryRow(ctx, `insert into learning_telegram_events(kind,entity_id,version,scheduled_for,expanded_at)
			values('assignment_due',gen_random_uuid(),1,$1,$2) returning id`, scheduledFor, expandedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	now := time.Now()
	old := now.Add(-8 * 24 * time.Hour)
	staleEvent := enqueue(now.Add(-48*time.Hour), nil)
	expiredEvent := enqueue(old, &old)
	retainedEvent := enqueue(old, &old)
	freshEvent := enqueue(now.Add(time.Hour), nil)
	exec(`insert into learning_telegram_deliveries(event_id,recipient_id,connected_at,scheduled_for)
		values($1,$2,$3,$3)`, retainedEvent, student.ID, old)
	if err := st.pruneLearningNotifications(ctx); err != nil {
		t.Fatal(err)
	}
	var remaining []int64
	if err := st.db.QueryRow(ctx, `select array(select id from learning_telegram_events where id=any($1) order by id)`,
		[]int64{staleEvent, expiredEvent, retainedEvent, freshEvent}).Scan(&remaining); err != nil || !slices.Equal(remaining, []int64{retainedEvent, freshEvent}) {
		t.Fatalf("Telegram events remaining after cleanup: %v %v", remaining, err)
	}

	// Both channels use the current relationship when preparing an already queued delivery.
	exec(`update learning_telegram_events set vk_expanded_at=statement_timestamp() where vk_expanded_at is null`)
	exec(`update learning_telegram_connections set unavailable_at=null where account_id=$1`, student.ID)
	exec(`insert into learning_vk_connections(account_id,vk_user_id,chat_id) values($1,202,202)`, student.ID)
	assign(time.Now().Add(48 * time.Hour))
	expand()
	vk := st.vkNotificationQueue()
	if err := vk.expand(ctx, 24*time.Hour, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	telegramJobs := claim()
	vkJobs, err := vk.claim(ctx)
	if err != nil || len(telegramJobs) != 1 || len(vkJobs) != 1 {
		t.Fatalf("expected one ready job per channel, Telegram %d VK %d: %v", len(telegramJobs), len(vkJobs), err)
	}
	for _, queued := range []struct {
		queue learningNotificationQueue
		job   learningNotificationJob
	}{{queue, telegramJobs[0]}, {vk, vkJobs[0]}} {
		ready, _, err := queued.queue.prepare(ctx, queued.job)
		if err != nil || ready.chatID == 0 {
			t.Fatalf("active relationship did not authorize queued delivery: %+v %v", ready, err)
		}
	}
	if err := st.EndRelation(ctx, tutor, relationID); err != nil {
		t.Fatal(err)
	}
	deliver(telegramJobs)
	assertButtons(nil)
	if err := vk.deliver(ctx, log, func(context.Context, int64, int64, string, string, string) error {
		t.Error("VK sent a queued notification after the relationship ended")
		return nil
	}, site, vkJobs[0]); err != nil {
		t.Fatal(err)
	}
}
