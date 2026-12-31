package store

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/telegram"
)

func TestFamilyPaymentTelegramAlertPostgres(t *testing.T) {
	ctx := t.Context()
	st := postgresTestStore(t, ctx)
	tg, vk := st.telegramNotificationQueue(), st.vkNotificationQueue()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	uuid := func() string {
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	user := func(name string, role domain.Role, chatID int64) domain.User {
		t.Helper()
		id := uuid()
		account := domain.User{ID: id, OrganizationID: DefaultOrganizationID, Email: id + "@example.test", DisplayName: name, Role: role}
		exec(`insert into users(id,organization_id,email,display_name,role,email_verified_at) values($1,$2,$3,$4,$5,now())`,
			account.ID, account.OrganizationID, account.Email, account.DisplayName, account.Role)
		exec(`insert into learning_telegram_connections(account_id,telegram_user_id,chat_id) values($1,$2,$2)`, account.ID, chatID)
		return account
	}
	const tutorChatID = 1001
	tutor := user("Репетитор получателя", domain.RoleTutor, tutorChatID)
	student := user("Ребёнок с чеком", domain.RoleStudent, 1002)
	parent := user("Отправитель чека", domain.RoleStudent, 1003)
	otherTutor := user("Другой преподаватель ребёнка", domain.RoleTutor, 1004)
	relationID := uuid()
	exec(`insert into relations(id,organization_id,tutor_id,student_id,status) values($1,$2,$3,$4,'active'),($5,$2,$6,$4,'active')`,
		relationID, DefaultOrganizationID, tutor.ID, student.ID, uuid(), otherTutor.ID)
	exec(`insert into guardian_links(organization_id,student_id,guardian_id,guardian_email,token_hash,status,accepted_at)
		values($1,$2,$3,$4,'fixture-receipt-guardian','active',clock_timestamp())`, DefaultOrganizationID, student.ID, parent.ID, parent.Email)
	exec(`insert into learning_vk_connections(account_id,vk_user_id,chat_id) values($1,1001,1001)`, tutor.ID)
	exec(`insert into learning_telegram_preferences(account_id,assignments,reviews,lessons) values($1,false,false,false)`, tutor.ID)

	const price = 125000
	plan := domain.EmptyTutorPlan()
	plan.Students = []domain.PlanStudent{{ID: uuid(), Name: student.DisplayName, RelationID: relationID, PriceKopecks: price, Duration: 60}}
	if _, err := st.SaveTutorPlan(ctx, tutor, plan); err != nil {
		t.Fatal(err)
	}
	var receipt bytes.Buffer
	if err := png.Encode(&receipt, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	submit := func(input domain.FamilyPaymentInput) string {
		t.Helper()
		id, err := st.RequestFamilyPayment(ctx, parent, relationID, input)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	expand := func(queue learningNotificationQueue) {
		t.Helper()
		if err := queue.expand(ctx, 24*time.Hour, 30*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(queue learningNotificationQueue) []learningNotificationJob {
		t.Helper()
		jobs, err := queue.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return jobs
	}
	onlyAlert := func() learningNotificationJob {
		t.Helper()
		expand(tg)
		jobs := claim(tg)
		if len(jobs) != 1 || jobs[0].kind != "family_payment_requested" {
			t.Fatalf("expected one receipt alert, got %+v", jobs)
		}
		return jobs[0]
	}
	const site = "https://repet.example.test"
	type alert struct {
		telegramTestMessage
		ProtectContent bool `json:"protect_content"`
	}
	alerts := make(chan alert, 4)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload alert
		if r.Method != http.MethodPost || r.URL.Path != "/bottest-only/sendMessage" || json.NewDecoder(r.Body).Decode(&payload) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		alerts <- payload
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer fixture.Close()
	client := telegram.NewLearningBotClient("test-only", fixture.URL, fixture.Client())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	deliver := func(job learningNotificationJob) {
		t.Helper()
		if err := tg.deliver(ctx, log, func(ctx context.Context, chatID, _ int64, text, button, href string) error {
			return client.Send(ctx, chatID, text, button, href)
		}, site, job); err != nil {
			t.Fatal(err)
		}
	}
	input := domain.FamilyPaymentInput{RequestID: uuid(), Lessons: 3, ExpectedPriceKopecks: price,
		Filename: "private-receipt.png", Receipt: receipt.Bytes()}
	id := submit(input)
	if submit(input) != id {
		t.Fatal("retry returned a different payment")
	}
	expand(vk)
	if len(claim(vk)) != 0 {
		t.Fatal("payment alert was exposed to VK")
	}
	deliver(onlyAlert())
	select {
	case message := <-alerts:
		buttons := message.Markup.Keyboard
		if message.ChatID != tutorChatID || !message.ProtectContent || message.Text != "Новый чек на проверку в «Репете»." ||
			len(buttons) != 1 || len(buttons[0]) != 1 || buttons[0][0].URL != site+"/family?view=payments#payment-queue" {
			t.Fatal("payment alert disclosed details or used the wrong destination")
		}
	default:
		t.Fatal("the linked tutor did not receive the receipt alert")
	}
	expand(tg)
	if len(claim(tg)) != 0 {
		t.Fatal("replayed upload created a duplicate Telegram delivery")
	}
	checkRejection := func() {
		t.Helper()
		expand(tg)
		jobs := claim(tg)
		if len(jobs) != 1 || jobs[0].kind != "payment_rejected" {
			t.Fatalf("missing decision: %+v", jobs)
		}
		deliver(jobs[0])
		select {
		case msg := <-alerts:
			if msg.ChatID != 1003 || !msg.ProtectContent {
				t.Fatal("wrong rejection recipient")
			}
		default:
			t.Fatal("missing decision message")
		}
	}
	if err := st.ReconcilePayment(ctx, tutor, id, domain.PaymentDecision{Status: "rejected", Reason: "Transfer not found"}); err != nil {
		t.Fatal(err)
	}
	checkRejection()
	input.RequestID = uuid()
	id = submit(input)
	alreadyReviewed := onlyAlert()
	if err := st.ReconcilePayment(ctx, tutor, id, domain.PaymentDecision{Status: "rejected", Reason: "Transfer not found"}); err != nil {
		t.Fatal(err)
	}
	deliver(alreadyReviewed)
	checkRejection()
	input.RequestID = uuid()
	submit(input)
	endedRelation := onlyAlert()
	if err := st.EndRelation(ctx, tutor, relationID); err != nil {
		t.Fatal(err)
	}
	deliver(endedRelation)
	if len(alerts) != 0 {
		t.Fatal("sending recheck did not suppress the reviewed payment or ended relation")
	}
}
