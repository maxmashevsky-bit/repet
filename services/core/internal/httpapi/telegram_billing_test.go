package httpapi

import (
	"bytes"
	"encoding/base32"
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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
)

func TestWebBillingReauthenticationAndBotRemindersPostgres(t *testing.T) {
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
	otherTutor, otherTeacher := fixtureTutor(t, st, id()+"@example.test", "Other teacher", "password123")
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
	// Every run links new users. Reusing an earlier run's chat IDs conflicts
	// with those users even when their web sessions have expired.
	chatBase, err := strconv.ParseInt(strings.ReplaceAll(id(), "-", "")[:12], 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	ownerChat := int(chatBase) + 1
	cfg := config.Config{TutorApplicationOwnerEmail: tutor.Email, TelegramBridgeChatID: int64(ownerChat),
		TelegramBridgeSecret: "test-only-machine-credential-not-for-use", RequestBodyLimitByte: 1 << 20}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewServer(cfg, logger, st, auth.DevProvider{})
	botHandler := NewBotInternalServer(cfg, logger, st)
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
		service := strings.HasPrefix(path, "internal/telegram/")
		if service {
			r.Header.Set("Authorization", "Bearer "+cfg.TelegramBridgeSecret)
			r.Header.Set("X-Telegram-Private-Chat-Id", strconv.Itoa(ownerChat))
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		if service {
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
	const reauthPath = "family/billing/reauthenticate"
	const pendingPath = "family/payments/pending"
	correct := map[string]string{"password": "password123"}
	call(nil, "POST", reauthPath, correct, 401, nil)
	wrong := call(parent, "POST", reauthPath, map[string]string{"password": "wrong-password"}, 403, nil)
	if !bytes.Contains(wrong.Body.Bytes(), []byte("billing_password_invalid")) {
		t.Fatal("wrong password did not return the billing verification error")
	}
	call(parent, "GET", historyPath, nil, 403, nil)
	call(parent, "POST", historyPath, input, 403, nil)
	call(teacher, "GET", pendingPath, nil, 403, nil)
	for _, session := range []*http.Cookie{parent, child, teacher, otherTeacher} {
		call(session, "POST", reauthPath, correct, 204, nil)
	}
	secondToken, err := st.CreateSession(ctx, guardian, "second browser", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	secondParent := &http.Cookie{Name: store.SessionCookieName, Value: secondToken}
	call(secondParent, "GET", historyPath, nil, 403, nil)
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
	call(teacher, "GET", pendingPath, nil, 200, &pending)
	if pending.Total != 1 || len(pending.Items) != 1 || pending.Items[0].ID != payment.ID || pending.Items[0].StudentName != student.DisplayName {
		t.Fatalf("wrong pending payments: %+v", pending)
	}
	call(otherTeacher, "GET", historyPath, nil, 404, nil)
	call(parent, "GET", pendingPath, nil, 403, nil)
	botPayment := "internal/telegram/payments/" + payment.ID
	webPayment := "family/payments/" + payment.ID
	call(nil, "GET", "internal/telegram/payments/pending", nil, 404, nil)
	call(nil, "GET", "internal/telegram/relations/"+relation.ID+"/billing", nil, 404, nil)
	call(nil, "GET", botPayment+"/receipt", nil, 404, nil)
	call(secondParent, "GET", webPayment+"/receipt", nil, 403, nil)
	call(otherTeacher, "GET", webPayment+"/receipt", nil, 404, nil)
	call(child, "GET", webPayment+"/receipt", nil, 404, nil)
	receipt := call(teacher, "GET", webPayment+"/receipt", nil, 200, nil)
	if _, err := png.Decode(receipt.Body); err != nil || receipt.Header().Get("Content-Type") != "image/png" || receipt.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("receipt was not served as a private PNG", err)
	}
	billingPath := "family/students/" + student.ID + "/billing"
	var accounts []domain.FamilyBillingAccount
	call(parent, "GET", billingPath, nil, 200, &accounts)
	if len(accounts) != 1 || accounts[0].Balance != 0 || accounts[0].PriceKopecks == nil || *accounts[0].PriceKopecks != price {
		t.Fatalf("pending payment changed balance or tariff: %+v", accounts)
	}
	confirmed := map[string]any{"status": "confirmed", "credited_lessons": 3, "received_kopecks": 3 * price}
	call(otherTeacher, "PATCH", webPayment, confirmed, 404, nil)
	call(parent, "PATCH", webPayment, confirmed, 403, nil)
	call(nil, "PATCH", botPayment, confirmed, 404, nil)
	if _, err := pool.Exec(ctx, "update sessions set family_billing_verified_at=clock_timestamp()-interval '6 minutes' where token_hash=$1", platform.TokenHash(teacher.Value)); err != nil {
		t.Fatal(err)
	}
	call(teacher, "PATCH", webPayment, confirmed, 403, nil)
	call(teacher, "POST", reauthPath, correct, 204, nil)
	call(teacher, "PATCH", webPayment, map[string]string{"status": "confirmed"}, 400, nil)
	call(teacher, "PATCH", webPayment, confirmed, 200, nil)
	call(teacher, "PATCH", webPayment, confirmed, 200, nil)
	call(teacher, "PATCH", webPayment, map[string]string{"status": "rejected", "decision_reason": "Not received"}, 409, nil)
	var history domain.CatalogPage[domain.FamilyPayment]
	call(parent, "GET", historyPath, nil, 200, &history)
	if history.Total != 1 || len(history.Items) != 1 || history.Items[0].Status != "confirmed" {
		t.Fatalf("guardian did not see the tutor's decision: %+v", history)
	}
	call(secondParent, "POST", reauthPath, correct, 204, nil)
	call(secondParent, "GET", webPayment+"/receipt", nil, 200, nil)
	call(secondParent, "POST", "auth/logout", nil, 200, nil)
	call(secondParent, "GET", webPayment+"/receipt", nil, 401, nil)
	call(parent, "GET", webPayment+"/receipt", nil, 200, nil)
	imageBytes.Reset()
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	input.RequestID, input.Receipt = id(), imageBytes.Bytes()
	var declined struct{ ID string }
	call(parent, "POST", historyPath, input, 201, &declined)
	call(teacher, "PATCH", "family/payments/"+declined.ID, map[string]string{"status": "rejected", "decision_reason": "Not received"}, 200, nil)
	call(teacher, "GET", pendingPath, nil, 200, &pending)
	if pending.Total != 0 || len(pending.Items) != 0 {
		t.Fatal("a decision left the pending queue out of date")
	}

	var lesson domain.Lesson
	now := time.Now()
	call(teacher, "POST", "lessons", map[string]any{"relation_id": relation.ID, "title": "Private lesson topic", "starts_at": now.Add(time.Hour), "ends_at": now.Add(2 * time.Hour)}, 201, &lesson)
	var calendar store.CalendarLessonsPage
	params := url.Values{"from": {now.Format(time.RFC3339)}, "to": {now.Add(2 * time.Hour).Format(time.RFC3339)}}
	call(nil, "GET", "internal/telegram/calendar/lessons?"+params.Encode(), nil, 200, &calendar)
	if len(calendar.Lessons) != 1 || calendar.Lessons[0].ID != lesson.ID {
		t.Fatal("bot calendar did not return the lesson from the website")
	}
	workflowPath := "lessons/" + lesson.ID + "/workflow"
	call(nil, "PATCH", "internal/telegram/"+workflowPath, map[string]any{"action": "start", "revision": 0}, 200, nil)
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
	response := call(nil, "GET", "internal/telegram/reminders", nil, 200, &reminders)
	if !includesReminder() || bytes.Contains(response.Body.Bytes(), []byte(lesson.Title)) {
		t.Fatal("bot did not get the due reminder or received private lesson content")
	}
	call(teacher, "PATCH", workflowPath, map[string]any{"action": "topic", "topic": "Дроби", "revision": 1}, 200, nil)
	call(nil, "GET", "internal/telegram/reminders", nil, 200, &reminders)
	if includesReminder() {
		t.Fatal("the topic reminder is still due after saving the topic")
	}
	call(teacher, "PATCH", workflowPath, map[string]any{"action": "finish", "revision": 2, "expected_kind": "paid", "expected_kopecks": price}, 200, nil)
	call(parent, "GET", billingPath, nil, 200, &accounts)
	if len(accounts) != 1 || accounts[0].Balance != 2 || accounts[0].UsedLessons != 1 {
		t.Fatalf("wrong web balance after the lesson: %+v", accounts)
	}

	t.Run("confirmed Telegram roles and receipt intake", func(t *testing.T) {
		guardianChat, studentChat, otherTutorChat := ownerChat+1, ownerChat+2, ownerChat+3
		const portalPath = "internal/telegram/portal/"
		cfg.AuthMFAKey = bytes.Repeat([]byte{1}, 32)
		cfg.LearningTelegram = config.LearningTelegramConfig{
			Username: "RepetFixtureBot", LinkSecret: "synthetic-telegram-learning-link", UseBridge: true,
		}
		handler = NewServer(cfg, logger, st, auth.DevProvider{})
		botHandler = NewBotInternalServer(cfg, logger, st)
		botCall := func(chat int, method, path, secret string, input any, status int, out any) {
			t.Helper()
			data, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequestWithContext(ctx, method, "/api/v1/"+path, bytes.NewReader(data))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+secret)
			r.Header.Set("X-Telegram-Private-Chat-Id", strconv.Itoa(chat))
			w := httptest.NewRecorder()
			botHandler.ServeHTTP(w, r)
			if w.Code != status {
				t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, w.Code, status, w.Body)
			}
			if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
				t.Fatalf("invalid response: %s", w.Body)
			}
		}
		bridge := cfg.TelegramBridgeSecret
		botCall(guardianChat, "GET", portalPath+"menu", "wrong", nil, 401, nil)
		botCall(-guardianChat, "GET", portalPath+"menu", bridge, nil, 403, nil)
		botCall(guardianChat, "GET", portalPath+"menu", bridge, nil, 404, nil)
		call(teacher, "POST", "me/telegram/link", nil, 403, nil)
		botCall(ownerChat, "GET", "internal/telegram/students", bridge, nil, 403, nil)
		botCall(otherTutorChat, "GET", "internal/telegram/students", bridge, nil, 403, nil)
		if _, err := pool.Exec(ctx, `update users set email_verified_at=clock_timestamp() where id in($1,$2,$3)`, student.ID, guardian.ID, otherTutor.ID); err != nil {
			t.Fatal(err)
		}
		const linkPath = "me/telegram/link"
		linkAccount := func(session *http.Cookie, chat int) {
			t.Helper()
			var link struct {
				StartURL string                            `json:"start_url"`
				Request  store.LearningTelegramLinkRequest `json:"request"`
			}
			call(session, "POST", linkPath, nil, 201, &link)
			href, err := url.Parse(link.StartURL)
			if err != nil {
				t.Fatal(err)
			}
			botCall(chat, "POST", strings.TrimPrefix(telegram.LearningLinkEndpoint, "/api/v1/"), cfg.LearningTelegram.LinkSecret,
				telegram.LearningLinkRedemption{Code: href.Query().Get("start"), UserID: int64(chat), ChatID: int64(chat), DisplayName: "Fixture"}, 200, nil)
			call(session, "POST", linkPath+"/"+link.Request.ID+"/confirm", nil, 200, nil)
		}
		linkAccount(parent, guardianChat)
		linkAccount(child, studentChat)
		var menu domain.TelegramMenu
		botCall(guardianChat, "GET", portalPath+"menu", bridge, nil, 200, &menu)
		if !menu.Guardian || menu.Student || menu.TutorReady {
			t.Fatalf("guardian menu: %+v", menu)
		}
		botCall(studentChat, "GET", portalPath+"menu", bridge, nil, 200, &menu)
		if !menu.Student || menu.Guardian || menu.TutorReady {
			t.Fatalf("student menu: %+v", menu)
		}
		enrollMFA := func(session *http.Cookie) *http.Cookie {
			t.Helper()
			var mfa struct {
				Key string `json:"setup_key"`
			}
			call(session, "POST", "auth/mfa/enroll", correct, 200, &mfa)
			secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(mfa.Key)
			if err != nil {
				t.Fatal(err)
			}
			res := call(session, "POST", "auth/mfa/confirm", map[string]string{"code": auth.TOTPCode(secret, time.Now().Unix()/30)}, 200, nil)
			return res.Result().Cookies()[0]
		}
		teacher = enrollMFA(teacher)
		linkAccount(teacher, ownerChat)
		otherTeacher = enrollMFA(otherTeacher)
		linkAccount(otherTeacher, otherTutorChat)
		botCall(ownerChat, "GET", portalPath+"menu", bridge, nil, 200, &menu)
		if !menu.TutorReady || !menu.Tutor || menu.Guardian {
			t.Fatalf("tutor menu: %+v", menu)
		}
		botCall(ownerChat, "GET", "internal/telegram/students", bridge, nil, 200, nil)
		const recordsPath = portalPath + "records?section="
		botCall(guardianChat, "GET", recordsPath+"students", bridge, nil, 403, nil)
		botCall(guardianChat, "GET", "internal/telegram/students", bridge, nil, 403, nil)
		botCall(ownerChat, "GET", recordsPath+"students&account_id="+student.ID, bridge, nil, 400, nil)
		var records domain.TelegramRecords
		botCall(ownerChat, "GET", recordsPath+"students", bridge, nil, 200, &records)
		if len(records.Items) != 1 || records.Items[0].ID != student.ID {
			t.Fatalf("bot roster differs from the active website relation: %+v", records)
		}
		botCall(guardianChat, "GET", recordsPath+"children", bridge, nil, 200, &records)
		if len(records.Items) != 1 || records.Items[0].ID != student.ID {
			t.Fatalf("wrong linked children: %+v", records)
		}
		botCall(studentChat, "GET", recordsPath+"calendar&student_id="+student.ID, bridge, nil, 404, nil)
		botCall(guardianChat, "GET", recordsPath+"homework&student_id="+id(), bridge, nil, 404, nil)

		var websitePlan domain.TutorPlan
		call(teacher, "GET", "tutor-planner", nil, 200, &websitePlan)
		siteCard := domain.PlanStudent{ID: id(), Name: "Карточка с сайта", Duration: 60}
		websitePlan.Students = append(websitePlan.Students, siteCard)
		call(teacher, "PUT", "tutor-planner", websitePlan, 200, nil)
		botCardID := id()
		botCall(ownerChat, "POST", "internal/telegram/planner/students", bridge,
			map[string]string{"name": "Карточка из Telegram", "request_id": botCardID}, 201, nil)
		call(teacher, "GET", "tutor-planner", nil, 200, &websitePlan)
		botCall(ownerChat, "GET", recordsPath+"cards", bridge, nil, 200, &records)
		if len(websitePlan.Students) != 3 || len(records.Items) != 3 {
			t.Fatal("website and Telegram did not read the same plan")
		}
		for i, card := range websitePlan.Students {
			if records.Items[i].ID != card.ID || records.Items[i].Name != card.Name {
				t.Fatal("plan lists differ after writing from both interfaces")
			}
		}

		const bridgePlan = "internal/telegram/planner"
		var otherPlan domain.TutorPlan
		call(otherTeacher, "GET", "tutor-planner", nil, 200, &otherPlan)
		siteCard.ID = id()
		otherPlan.Students = append(otherPlan.Students, siteCard)
		call(otherTeacher, "PUT", "tutor-planner", otherPlan, 200, nil)
		var cards struct{ Students []telegramPlanCard }
		botCall(otherTutorChat, "GET", bridgePlan, bridge, nil, 200, &cards)
		if len(cards.Students) != 1 || cards.Students[0].ID != siteCard.ID {
			t.Fatalf("linked tutor did not see their own plan: %+v", cards)
		}
		otherCardID := id()
		botCall(otherTutorChat, "POST", bridgePlan+"/students", bridge,
			map[string]string{"name": "Новая карточка другого преподавателя", "request_id": otherCardID}, 201, nil)
		call(otherTeacher, "GET", "tutor-planner", nil, 200, &otherPlan)
		if len(otherPlan.Students) != 2 || otherPlan.Students[1].ID != otherCardID {
			t.Fatalf("Telegram did not update the linked tutor's web plan: %+v", otherPlan.Students)
		}
		botCall(ownerChat, "GET", bridgePlan, bridge, nil, 200, &cards)
		if len(cards.Students) != len(websitePlan.Students) || cards.Students[2].ID != botCardID {
			t.Fatalf("the other tutor's changes affected the owner's plan: %+v", cards)
		}
		call(otherTeacher, "DELETE", "me/telegram", nil, 200, nil)
		botCall(otherTutorChat, "GET", bridgePlan, bridge, nil, 403, nil)
		botCall(otherTutorChat, "POST", bridgePlan+"/students", bridge,
			map[string]string{"name": "После отключения", "request_id": id()}, 403, nil)

		starts := time.Now().Add(26 * time.Hour).Truncate(time.Second)
		var upcoming domain.Lesson
		call(teacher, "POST", "lessons", map[string]any{
			"relation_id": relation.ID, "title": "Новое занятие с сайта", "starts_at": starts, "ends_at": starts.Add(time.Hour),
		}, 201, &upcoming)
		findRecord := func(chat int, path, recordID string) domain.TelegramRecord {
			t.Helper()
			var page domain.TelegramRecords
			botCall(chat, "GET", recordsPath+path, bridge, nil, 200, &page)
			for _, item := range page.Items {
				if item.ID == recordID {
					return item
				}
			}
			t.Fatalf("%s missing from %s: %+v", recordID, path, page)
			return domain.TelegramRecord{}
		}
		guardianCalendar := "calendar&student_id=" + student.ID
		if item := findRecord(studentChat, "calendar", upcoming.ID); item.At == nil || !item.At.Equal(starts) {
			t.Fatalf("wrong time for newly created lesson: %+v", item)
		}
		if item := findRecord(guardianChat, guardianCalendar, upcoming.ID); item.Name != upcoming.Title {
			t.Fatalf("wrong family lesson: %+v", item)
		}
		rescheduled := starts.Add(90 * time.Minute)
		call(teacher, "PATCH", "lessons/"+upcoming.ID+"/workflow", map[string]any{
			"action": "reschedule", "revision": 0, "starts_at": rescheduled, "ends_at": rescheduled.Add(time.Hour),
		}, 200, nil)
		if item := findRecord(studentChat, "calendar", upcoming.ID); item.At == nil || !item.At.Equal(rescheduled) {
			t.Fatalf("calendar still shows the old time: %+v", item)
		}
		call(teacher, "PATCH", "lessons/"+upcoming.ID+"/workflow", map[string]any{"action": "cancel", "revision": 1}, 200, nil)
		if item := findRecord(guardianChat, guardianCalendar, upcoming.ID); item.Status != "cancelled" {
			t.Fatalf("family calendar did not update after cancellation: %+v", item)
		}

		var assignment domain.Assignment
		call(teacher, "POST", "assignments", map[string]any{
			"student_id": student.ID, "title": "Задание с сайта", "subject": "Математика", "topic": "Дроби", "body": "Решить пример",
			"due_at": starts, "max_score": 10,
		}, 201, &assignment)
		if item := findRecord(studentChat, "homework", assignment.ID); item.Status != "assigned" {
			t.Fatalf("wrong status for the new assignment: %+v", item)
		}
		call(child, "POST", "assignments/"+assignment.ID+"/submit", map[string]any{
			"answer": "6", "expected_submission_revision": 0,
		}, 200, nil)
		if item := findRecord(ownerChat, "homework", assignment.ID); item.Status != "submitted" || item.Details != student.DisplayName {
			t.Fatalf("tutor bot did not receive the submitted status: %+v", item)
		}
		call(teacher, "POST", "assignments/"+assignment.ID+"/grade", map[string]any{
			"score": 8, "feedback": "Проверено", "expected_submission_revision": 1,
		}, 200, nil)
		if item := findRecord(guardianChat, "homework&student_id="+student.ID, assignment.ID); item.Status != "done" {
			t.Fatalf("family bot did not receive the new grade status: %+v", item)
		}
		var targets domain.TelegramReceiptTargets
		botCall(guardianChat, "GET", portalPath+"receipt-targets", bridge, nil, 200, &targets)
		if len(targets.Items) != 1 || targets.Items[0].RelationID != relation.ID {
			t.Fatalf("receipt targets: %+v", targets)
		}
		var draft domain.TelegramReceiptDraft
		selectRelation := domain.TelegramReceiptAction{Action: "select", RelationID: relation.ID}
		botCall(studentChat, "POST", portalPath+"receipt", bridge, selectRelation, 404, nil)
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, selectRelation, 200, &draft)
		if !platform.ValidUUID(draft.ID) || draft.Price != price {
			t.Fatalf("receipt draft: %+v", draft)
		}
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, domain.TelegramReceiptAction{Action: "quantity", DraftID: draft.ID, Lessons: 2}, 200, &draft)
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, domain.TelegramReceiptAction{Action: "attach", DraftID: draft.ID, FileID: "synthetic_image", Filename: "receipt.png"}, 200, &draft)
		if draft.Lessons != 2 || draft.FileID == "" || draft.PaymentID != "" || draft.RelationID != relation.ID ||
			draft.StudentName != student.DisplayName || draft.TutorName != tutor.DisplayName {
			t.Fatalf("receipt was not staged: %+v", draft)
		}
		var resumed domain.TelegramReceiptDraft
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, selectRelation, 200, &resumed)
		if resumed != draft {
			t.Fatal("reselecting the same recipient replaced the active draft")
		}
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, domain.TelegramReceiptAction{Action: "select", RelationID: id()}, 409, nil)
		submit := domain.TelegramReceiptAction{Action: "submit", DraftID: draft.ID, FileID: draft.FileID, Receipt: input.Receipt}
		botCall(studentChat, "POST", portalPath+"receipt", bridge, submit, 404, nil)
		var submitted, repeated domain.TelegramReceiptDraft
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, submit, 200, &submitted)
		botCall(guardianChat, "POST", portalPath+"receipt", bridge, submit, 200, &repeated)
		if submitted.PaymentID == "" || submitted.PaymentID != repeated.PaymentID || submitted.FileID != "" {
			t.Fatal("receipt retry did not reuse the payment or retained the Telegram file ID")
		}
		path := "family/payments/" + submitted.PaymentID
		call(teacher, "GET", path+"/receipt", nil, 403, nil)
		call(teacher, "POST", reauthPath, correct, 204, nil)
		call(otherTeacher, "POST", reauthPath, correct, 204, nil)
		call(otherTeacher, "GET", path+"/receipt", nil, 404, nil)
		call(teacher, "GET", path+"/receipt", nil, 200, nil)
		call(teacher, "GET", pendingPath, nil, 200, &pending)
		if pending.Total != 1 || pending.Items[0].ID != submitted.PaymentID {
			t.Fatalf("wrong web queue: %+v", pending)
		}
		call(parent, "GET", billingPath, nil, 200, &accounts)
		if accounts[0].Balance != 2 {
			t.Fatal("Telegram submission changed the balance before approval")
		}
		call(teacher, "PATCH", path, map[string]any{"status": "confirmed", "credited_lessons": 2, "received_kopecks": 2 * price}, 200, nil)
		call(parent, "GET", billingPath, nil, 200, &accounts)
		if accounts[0].Balance != 4 {
			t.Fatal("approved Telegram payment did not credit the balance")
		}
		if _, err = pool.Exec(ctx, `update account_totp set enabled_at=clock_timestamp() where user_id=$1`, tutor.ID); err != nil {
			t.Fatal(err)
		}
		botCall(ownerChat, "GET", "internal/telegram/students", bridge, nil, 403, nil)
		botCall(ownerChat, "GET", recordsPath+"cards", bridge, nil, 403, nil)
		call(parent, "DELETE", "me/telegram", nil, 200, nil)
		botCall(guardianChat, "GET", portalPath+"menu", bridge, nil, 404, nil)
		botCall(guardianChat, "GET", recordsPath+guardianCalendar, bridge, nil, 404, nil)
	})
}
