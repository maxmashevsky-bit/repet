package httpapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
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

func TestTelegramBillingAndRemindersPostgres(t *testing.T) {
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
	id := func() string {
		value, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	tutor, teacher := fixtureTutor(t, st, id()+"@example.test", "Teacher", "password123")
	_, otherTeacher := fixtureTutor(t, st, id()+"@example.test", "Other teacher", "password123")
	register := func(name string) (domain.User, *http.Cookie) {
		u, token, err := st.RegisterUser(ctx, id()+"@example.test", name, "password123", domain.RoleStudent, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return u, &http.Cookie{Name: store.SessionCookieName, Value: token}
	}
	student, child := register("Student")
	guardian, parent := register("Parent")
	if _, err := pool.Exec(ctx, "update users set email_verified_at=now() where id=$1", tutor.ID); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{TutorApplicationOwnerEmail: tutor.Email, TelegramBridgeChatID: 421,
		TelegramBridgeSecret: "test-only-machine-credential-not-for-use", RequestBodyLimitByte: 1 << 20}
	handler := NewServer(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{})
	call := func(cookie *http.Cookie, method, path string, input any, status int, out any) *httptest.ResponseRecorder {
		t.Helper()
		var body io.Reader
		if input != nil {
			data, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		r := httptest.NewRequestWithContext(ctx, method, "/api/v1/"+path, body)
		r.Header.Set("Content-Type", "application/json")
		if cookie == nil {
			r.Header.Set("Authorization", "Bearer "+cfg.TelegramBridgeSecret)
			r.Header.Set("X-Telegram-Private-Chat-Id", "421")
		} else {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	var invitation struct{ Token string }
	call(teacher, "POST", "invitations", map[string]string{"student_email": student.Email}, 201, &invitation)
	var relation domain.Relation
	call(child, "POST", "invitations/"+invitation.Token+"/accept", map[string]any{}, 201, &relation)
	_, familyToken, err := st.CreateGuardianInvitation(ctx, student, domain.GuardianInviteInput{GuardianEmail: guardian.Email, ConfirmShare: true})
	if err != nil {
		t.Fatal(err)
	}
	call(parent, "POST", "family/invitations/accept", map[string]string{"token": familyToken}, 200, nil)
	plan := domain.EmptyTutorPlan()
	const price = 125000
	plan.Students = []domain.PlanStudent{{ID: id(), Name: student.DisplayName, RelationID: relation.ID, PriceKopecks: price, Duration: 60}}
	call(teacher, "PUT", "tutor-planner", plan, 200, nil)

	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	input := domain.FamilyPaymentInput{RequestID: id(), Lessons: 3, ExpectedPriceKopecks: price, Filename: "receipt.png", Receipt: imageBytes.Bytes()}
	historyPath := "family/relations/" + relation.ID + "/payments"
	call(child, "POST", historyPath, input, 404, nil)
	call(parent, "POST", historyPath, map[string]string{"guardian_id": guardian.ID}, 400, nil)
	input.ExpectedPriceKopecks++
	call(parent, "POST", historyPath, input, 409, nil)
	input.ExpectedPriceKopecks = price
	var payment, replay struct{ ID string }
	call(parent, "POST", historyPath, input, 201, &payment)
	call(parent, "POST", historyPath, input, 201, &replay)
	if payment.ID == "" || payment.ID != replay.ID {
		t.Fatal("replayed receipt created a different payment")
	}
	var pending domain.CatalogPage[domain.PendingFamilyPayment]
	call(nil, "GET", "telegram/payments/pending", nil, 200, &pending)
	if pending.Total != 1 || len(pending.Items) != 1 || pending.Items[0].ID != payment.ID || pending.Items[0].StudentName != student.DisplayName {
		t.Fatalf("wrong pending payments: %+v", pending)
	}
	call(otherTeacher, "GET", historyPath, nil, 404, nil)
	call(parent, "GET", "family/payments/pending", nil, 403, nil)
	botPayment := "telegram/payments/" + payment.ID
	webPayment := "family/payments/" + payment.ID
	call(otherTeacher, "GET", webPayment+"/receipt", nil, 404, nil)
	call(child, "GET", webPayment+"/receipt", nil, 404, nil)
	receipt := call(nil, "GET", botPayment+"/receipt", nil, 200, nil)
	if _, err := png.Decode(receipt.Body); err != nil || receipt.Header().Get("Content-Type") != "image/png" || receipt.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("telegram receipt was not served as a private PNG", err)
	}
	botBalance := "telegram/relations/" + relation.ID + "/billing"
	var balance domain.FamilyBillingAccount
	call(nil, "GET", botBalance, nil, 200, &balance)
	if balance.Balance != 0 || balance.PriceKopecks == nil || *balance.PriceKopecks != price {
		t.Fatalf("pending payment changed balance or tariff: %+v", balance)
	}
	confirmed := map[string]string{"status": "confirmed"}
	call(otherTeacher, "PATCH", webPayment, confirmed, 404, nil)
	call(parent, "PATCH", webPayment, confirmed, 403, nil)
	call(nil, "PATCH", botPayment, confirmed, 200, nil)
	call(teacher, "PATCH", webPayment, confirmed, 200, nil)
	call(nil, "PATCH", botPayment, map[string]string{"status": "rejected"}, 409, nil)
	var history domain.CatalogPage[domain.FamilyPayment]
	call(parent, "GET", historyPath, nil, 200, &history)
	if history.Total != 1 || len(history.Items) != 1 || history.Items[0].Status != "confirmed" {
		t.Fatalf("website did not see the bot's decision: %+v", history)
	}
	imageBytes.Reset()
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	input.RequestID, input.Receipt = id(), imageBytes.Bytes()
	var declined struct{ ID string }
	call(parent, "POST", historyPath, input, 201, &declined)
	call(teacher, "PATCH", "family/payments/"+declined.ID, map[string]string{"status": "rejected"}, 200, nil)
	call(nil, "GET", "telegram/payments/pending", nil, 200, &pending)
	if pending.Total != 0 || len(pending.Items) != 0 {
		t.Fatal("a web decision left the bot queue out of date")
	}

	var lesson domain.Lesson
	now := time.Now()
	call(teacher, "POST", "lessons", map[string]any{"relation_id": relation.ID, "title": "Private lesson topic", "starts_at": now.Add(time.Hour), "ends_at": now.Add(2 * time.Hour)}, 201, &lesson)
	var calendar store.CalendarLessonsPage
	params := url.Values{"from": {now.Format(time.RFC3339)}, "to": {now.Add(2 * time.Hour).Format(time.RFC3339)}}
	call(nil, "GET", "telegram/calendar/lessons?"+params.Encode(), nil, 200, &calendar)
	if len(calendar.Lessons) != 1 || calendar.Lessons[0].ID != lesson.ID {
		t.Fatal("bot calendar did not return the lesson from the website")
	}
	workflowPath := "lessons/" + lesson.ID + "/workflow"
	call(nil, "PATCH", "telegram/"+workflowPath, map[string]any{"action": "start", "revision": 0}, 200, nil)
	if _, err := pool.Exec(ctx, "update lessons set actual_started_at=clock_timestamp()-interval '31 minutes' where id=$1", lesson.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueLessonReminders(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	var reminders domain.CatalogPage[store.TutorLessonReminder]
	reminderID := "topic:" + lesson.ID
	includesReminder := func() bool {
		for _, reminder := range reminders.Items {
			if reminder.ID == reminderID {
				return true
			}
		}
		return false
	}
	response := call(nil, "GET", "telegram/reminders", nil, 200, &reminders)
	if !includesReminder() || bytes.Contains(response.Body.Bytes(), []byte(lesson.Title)) {
		t.Fatal("bot did not get the due reminder or received private lesson content")
	}
	call(teacher, "PATCH", workflowPath, map[string]any{"action": "topic", "topic": "Дроби", "revision": 1}, 200, nil)
	call(nil, "GET", "telegram/reminders", nil, 200, &reminders)
	if includesReminder() {
		t.Fatal("the topic reminder is still due after saving the topic")
	}
	call(teacher, "PATCH", workflowPath, map[string]any{"action": "finish", "revision": 2}, 200, nil)
	call(nil, "GET", botBalance, nil, 200, &balance)
	var accounts []domain.FamilyBillingAccount
	call(parent, "GET", "family/students/"+student.ID+"/billing", nil, 200, &accounts)
	if balance.Balance != 2 || balance.UsedLessons != 1 || len(accounts) != 1 || accounts[0].Balance != balance.Balance {
		t.Fatalf("website and bot disagree on balance after the lesson: %+v / %+v", accounts, balance)
	}
}
