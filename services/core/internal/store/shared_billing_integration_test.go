package store

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestSharedBillingLifecyclePostgres(t *testing.T) {
	ctx := t.Context()
	st := postgresTestStore(t, ctx)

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
		account := domain.User{ID: uuid(), OrganizationID: DefaultOrganizationID, Email: fmt.Sprintf("billing-%d@example.test", chatID), DisplayName: name, Role: role}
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(n int, money int64, unpaid int) {
		t.Helper()
		for _, u := range []domain.User{tutor, student, parent} {
			a, err := st.FamilyBillingAccounts(ctx, u, student.ID)
			must(err)
			found := false
			for _, b := range a {
				if b.RelationID == relationID {
					found = true
					if b.Balance != n || b.Remaining != money || b.Unpaid != unpaid {
						t.Fatalf("want %d %d %d got %+v", n, money, unpaid, b)
					}
				}
			}
			if !found {
				t.Fatal("account missing")
			}
		}
	}
	request := func(n int) domain.FamilyPaymentInput {
		var buf bytes.Buffer
		must(png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, n+2, 10))))
		return domain.FamilyPaymentInput{RequestID: uuid(), Filename: "transfer.png", ExpectedPriceKopecks: price, Lessons: n, Receipt: buf.Bytes()}
	}
	lesson := func() string {
		lid := uuid()
		exec(`insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,starts_at,ends_at,status,created_by)
 values($1,$2,$3,$4,$5,'Geometry',now(),now()+interval '1 hour','scheduled',$4)`, lid, student.OrganizationID, relationID, tutor.ID, student.ID)
		return lid
	}
	start := func(id string) domain.LessonWorkflow {
		w, err := st.GetLessonWorkflow(ctx, tutor, id)
		must(err)
		w, err = st.ChangeLessonWorkflow(ctx, tutor, id, domain.LessonWorkflowInput{Action: "start", Revision: &w.Revision})
		must(err)
		return w
	}
	finish := func(id, kind string, amount int64, w domain.LessonWorkflow) {
		t.Helper()
		in := domain.LessonWorkflowInput{Action: "finish", ExpectedBalance: &w.Balance, Revision: &w.Revision, ExpectedKind: kind, ExpectedAmount: &amount, Free: kind == "free"}
		stale := in
		oldBalance := w.Balance + 1
		stale.ExpectedBalance = &oldBalance
		if _, e := st.ChangeLessonWorkflow(ctx, tutor, id, stale); !errors.Is(e, apperr.ErrConflict) {
			t.Fatalf("stale balance should return conflict: %v", e)
		}
		final, err := st.ChangeLessonWorkflow(ctx, tutor, id, in)
		must(err)
		if final.Charge != kind || final.Amount != amount {
			t.Fatal("unexpected charge")
		}
		if _, err = st.ChangeLessonWorkflow(ctx, tutor, id, in); err == nil {
			t.Fatal("duplicate finish accepted")
		}
	}
	before := lesson()
	finish(before, "awaiting", price, start(before))
	check(0, 0, 1)
	another := lesson()
	anotherWorkflow := start(another)
	amount := int64(price)
	if _, err := st.ChangeLessonWorkflow(ctx, tutor, another, domain.LessonWorkflowInput{
		Action: "finish", ExpectedBalance: &anotherWorkflow.Balance, Revision: &anotherWorkflow.Revision,
		ExpectedKind: "awaiting", ExpectedAmount: &amount,
	}); !errors.Is(err, apperr.ErrLessonDebtLimit) {
		t.Fatalf("second debt was accepted: %v", err)
	}
	for _, age := range []time.Duration{25 * time.Hour, 25 * time.Hour, 73 * time.Hour} {
		_, err := st.db.Exec(ctx, debtReminderSQL, time.Now().Add(age))
		must(err)
	}
	var reminders int
	must(st.db.QueryRow(ctx, `select count(*) from notifications where user_id in ($1,$2)
		and idempotency_key like 'debt_reminder:'||$3::text||':%'`, student.ID, parent.ID, before).Scan(&reminders))
	if reminders != 4 {
		t.Fatalf("want two reminders per participant, got %d", reminders)
	}
	r := request(4)
	if _, err := st.RequestFamilyPayment(ctx, student, relationID, r); err == nil {
		t.Fatal("self-pay before enable")
	}
	payment, err := st.RequestFamilyPayment(ctx, parent, relationID, r)
	must(err)
	if _, _, err = st.FamilyPaymentReceipt(ctx, student, payment); err == nil {
		t.Fatal("student saw parent receipt")
	}
	q, err := st.PendingFamilyPayments(ctx, tutor, 0)
	must(err)
	if len(q.Items) != 1 || q.Items[0].Unpaid != 1 {
		t.Fatal(q)
	}
	decision := domain.PaymentDecision{Status: "confirmed", Received: 3 * price, Credited: 3, Settle: 1}
	if st.ReconcilePayment(ctx, tutor, payment, decision) == nil {
		t.Fatal("reason missing")
	}
	decision.Reason = "Received amount differs"
	if st.ReconcilePayment(ctx, otherTutor, payment, decision) == nil {
		t.Fatal("unrelated tutor")
	}
	old, zero, one := 2, 0, 1
	decision.ExpectedBalance = &old
	if !errors.Is(st.ReconcilePayment(ctx, tutor, payment, decision), apperr.ErrConflict) {
		t.Fatal("stale credit preview accepted")
	}
	decision.ExpectedBalance, decision.ExpectedUnpaid = &zero, &zero
	if !errors.Is(st.ReconcilePayment(ctx, tutor, payment, decision), apperr.ErrConflict) {
		t.Fatal("stale debt preview accepted")
	}
	decision.ExpectedUnpaid = &one
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(input domain.PaymentDecision) { results <- st.ReconcilePayment(ctx, tutor, payment, input) }(decision)
	}
	must(<-results)
	must(<-results)
	must(st.ReconcilePayment(ctx, tutor, payment, decision))
	for i := 0; i < 2; i++ {
		must(st.RequestRefund(ctx, parent, payment))
	}
	if err := st.RequestRefund(ctx, student, payment); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("another family member requested refund: %v", err)
	}
	refunds, err := st.ListRefundRequests(ctx, tutor, 0)
	must(err)
	if len(refunds.Items) != 1 || refunds.Items[0].PaymentID != payment {
		t.Fatal("refund not delivered to the tutor once", refunds)
	}
	resolution := domain.RefundResolution{Decision: "returned", ReturnedKopecks: decision.Received / 2, Reason: "Test manual transfer"}
	if err := st.ResolveRefund(ctx, otherTutor, payment, resolution); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("refund resolution allowed outside teaching relation: %v", err)
	}
	for i := 0; i < 2; i++ {
		go func() { results <- st.ResolveRefund(ctx, tutor, payment, resolution) }()
	}
	must(<-results)
	must(<-results)
	changed := resolution
	changed.Reason = "Different replay"
	if err := st.ResolveRefund(ctx, tutor, payment, changed); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("different refund resolution replay: %v", err)
	}
	refunds, err = st.ListRefundRequests(ctx, tutor, 0)
	must(err)
	if len(refunds.Items) != 1 || refunds.Items[0].ReturnedKopecks != resolution.ReturnedKopecks || refunds.Items[0].ResolvedAt == "" {
		t.Fatal("manual resolution missing")
	}
	outside, err := st.ListRefundRequests(ctx, otherTutor, 0)
	must(err)
	if len(outside.Items) != 0 {
		t.Fatal("refund visible to another tutor")
	}
	var notices int
	must(st.db.QueryRow(ctx, `select count(*) from notifications where user_id=$1 and idempotency_key=$2`,
		tutor.ID, "family.refund:"+payment).Scan(&notices))
	if notices != 1 {
		t.Fatalf("want one refund inbox notification, got %d", notices)
	}
	_, err = st.db.Exec(ctx, debtReminderSQL, time.Now().Add(145*time.Hour))
	must(err)
	must(st.db.QueryRow(ctx, `select count(*) from notifications where user_id in ($1,$2)
		and idempotency_key like 'debt_reminder:'||$3::text||':%'`, student.ID, parent.ID, before).Scan(&reminders))
	if reminders != 4 {
		t.Fatalf("reminder after payment: %d", reminders)
	}

	decision.Credited = 2
	if st.ReconcilePayment(ctx, tutor, payment, decision) == nil {
		t.Fatal("changed replay accepted")
	}
	check(2, 2*price, 0)
	rev := 0
	must(st.SetBillingSettings(ctx, tutor, relationID, domain.BillingSettings{Revision: &rev, SelfPayment: true, Instructions: "Test only"}))
	if _, err = st.RequestFamilyPayment(ctx, student, relationID, r); err == nil {
		t.Fatal("duplicate receipt")
	}
	pay2, err := st.RequestFamilyPayment(ctx, student, relationID, request(51))
	must(err)
	must(st.ReconcilePayment(ctx, tutor, pay2, domain.PaymentDecision{Status: "confirmed", Credited: 3, Received: 10000, Reason: "Discount"}))
	check(5, 2*price+10000, 0)
	free := lesson()
	finish(free, "free", 0, start(free))
	check(5, 2*price+10000, 0)
	hw := func() error {
		_, e := st.CreateLessonAssignment(ctx, tutor, free, student.ID, "Homework", "Math", "Topic", "Solve", time.Now().Add(time.Hour), 100)
		return e
	}
	must(hw())
	if hw() == nil {
		t.Fatal("duplicate homework")
	}
	w, err := st.GetLessonWorkflow(ctx, tutor, free)
	must(err)
	if w.HomeworkSentAt == nil || w.HomeworkDueAt != nil {
		t.Fatal("reminder still active")
	}
	for _, sum := range []int64{price, price, 3334, 3333} {
		lid := lesson()
		finish(lid, "paid", sum, start(lid))
	}
	check(1, 3333, 0)
	a, b := lesson(), lesson()
	x, y := start(a), start(b)
	res := make(chan error, 2)
	run := func(id string, w domain.LessonWorkflow) {
		cost := int64(3333)
		_, e := st.ChangeLessonWorkflow(ctx, tutor, id, domain.LessonWorkflowInput{Action: "finish", ExpectedAmount: &cost, ExpectedKind: "paid", Revision: &w.Revision})
		res <- e
	}
	go run(a, x)
	go run(b, y)
	firstErr, secondErr := <-res, <-res
	if (firstErr == nil) == (secondErr == nil) {
		t.Fatal("one final credit must be consumed exactly once")
	}
	check(0, 0, 0)
	var count int
	must(st.db.QueryRow(ctx, `select count(*) from notifications where user_id=$1 and title in ('Занятие началось','Занятие завершено')`, parent.ID).Scan(&count))
	if count != 16 {
		t.Fatalf("unexpected parent notices: %d", count)
	}

	// One reminder per participant and scheduled version, even if the worker repeats.
	upcoming := lesson()
	exec(`update lessons set ends_at=now()+interval '22 hours', starts_at=now()+interval '21 hours' where id=$1`, upcoming)
	now := time.Now()
	for i := 0; i < 2; i++ {
		must(st.EnqueueLessonReminders(ctx, now))
	}
	must(st.db.QueryRow(ctx, `select count(*) from notifications where idempotency_key like 'payment_due:%'`).Scan(&count))
	if count != 2 {
		t.Fatalf("expected one notice per payer, got %d", count)
	}
	// The family has sent a receipt. A moved lesson must not create another request.
	_, err = st.RequestFamilyPayment(ctx, parent, relationID, request(5))
	must(err)
	exec(`update lessons set ends_at=now()+interval '23 hours', starts_at=now()+interval '22 hours' where id=$1`, upcoming)
	must(st.EnqueueLessonReminders(ctx, now))
	must(st.db.QueryRow(ctx, `select count(*) from notifications where idempotency_key like 'payment_due:%'`).Scan(&count))
	if count != 2 {
		t.Fatal("reminder was not suppressed")
	}
	queue := st.telegramNotificationQueue()
	must(queue.expand(ctx, time.Hour, time.Hour))
	var deliveries int
	must(st.db.QueryRow(ctx, `select count(*) from learning_telegram_deliveries d join learning_telegram_events e on e.id=d.event_id where e.kind='payment_due'`).Scan(&deliveries))
	if deliveries != 0 {
		t.Fatal("stale Telegram payment reminder")
	}
	// A top-up before the worker runs must not hide completion itself.
	for i := 0; i < 10; i++ {
		must(queue.expand(ctx, time.Hour, time.Hour))
	}
	completions := 0
	for i := 0; i < 10; i++ {
		jobs, err := queue.claim(ctx)
		must(err)
		if len(jobs) == 0 {
			break
		}
		for _, job := range jobs {
			if job.kind != "balance_last" && job.kind != "balance_empty" && job.kind != "lesson_unpaid" {
				continue
			}
			d, _, err := queue.prepare(ctx, job)
			must(err)
			if d.chatID == 0 || d.messageKind != "lesson_finished" {
				t.Fatal("wrong fallback after later payment", job.kind, d.messageKind)
			}
			completions++
		}
	}
	if completions == 0 {
		t.Fatal("missing completion after top-up")
	}

	// Re-running the worker must not duplicate the immediate notification.
	must(st.EnqueueLessonReminders(ctx, time.Now()))
	must(st.db.QueryRow(ctx, `select count(*) from notifications where user_id=$1
      and title='Занятие завершено' and idempotency_key like '%'||$2::text`, parent.ID, before).Scan(&count))
	if count != 1 {
		t.Fatalf("completion messages: got %d, want one", count)
	}
	exec(`update lessons set status='cancelled' where relation_id=$1 and status='scheduled'`, relationID)
	var first, second string
	for i := 1; i <= 21; i++ {
		lid := lesson()
		if i == 1 {
			first = lid
		}
		if i == 2 {
			second = lid
		}
		exec(`update lessons set starts_at=now()+$2::int*interval '1 day', ends_at=now()+$2::int*interval '1 day'+interval '1 hour' where id=$1`, lid, i)
	}
	day := time.Now().UTC().Truncate(24 * time.Hour)
	filter := domain.FamilyFilter{AnalyticsFilter: domain.AnalyticsFilter{From: day, To: day.AddDate(0, 0, 30)}, Section: domain.FamilyNextLesson}
	nearest := func(want string) {
		t.Helper()
		report, err := st.FamilyReport(ctx, parent, student.ID, filter)
		must(err)
		if len(report.Lessons.Items) != 1 || report.Lessons.Items[0].ID != want {
			t.Fatalf("unexpected next lesson: %+v", report.Lessons)
		}
	}
	nearest(first)
	exec(`update lessons set status='cancelled' where id=$1`, first)
	nearest(second)

	// Two guardians see the same balance but only their own receipt images.
	otherParent := user("Второй родитель", domain.RoleStudent, 1005)
	grantID := uuid()
	exec(`insert into guardian_links(id,organization_id,student_id,guardian_id,guardian_email,token_hash,status,accepted_at)
      values($1,$2,$3,$4,$5,'fixture-second-guardian','active',clock_timestamp())`,
		grantID, DefaultOrganizationID, student.ID, otherParent.ID, otherParent.Email)
	if _, _, e := st.FamilyPaymentReceipt(ctx, otherParent, payment); !errors.Is(e, apperr.ErrNotFound) {
		t.Fatalf("unrelated receipt should be hidden: %v", e)
	}
	own, e := st.RequestFamilyPayment(ctx, otherParent, relationID, request(7))
	must(e)
	mine, e := st.FamilyPayments(ctx, otherParent, relationID, 0)
	must(e)
	if len(mine.Items) != 1 || mine.Items[0].ID != own {
		t.Fatal("mixed receipt history")
	}
	must(st.ReconcilePayment(ctx, tutor, own, domain.PaymentDecision{Status: "confirmed", Received: 7 * price, Credited: 7}))
	check(7, 7*price, 0)
	secondAccounts, e := st.FamilyBillingAccounts(ctx, otherParent, student.ID)
	must(e)
	seen := false
	for _, a := range secondAccounts {
		if a.RelationID == relationID {
			seen = a.Balance == 7 && a.Remaining == 7*price
		}
	}
	if !seen {
		t.Fatal("second guardian missed shared balance")
	}
	if _, _, e = st.FamilyPaymentReceipt(ctx, parent, own); !errors.Is(e, apperr.ErrNotFound) {
		t.Fatalf("second receipt should be hidden: %v", e)
	}
	must(st.RevokeGuardianLink(ctx, student, grantID))
	inactive, e := st.FamilyBillingAccounts(ctx, otherParent, student.ID)
	must(e)
	if len(inactive) != 0 {
		t.Fatal("revoked guardian retained access to balance")
	}
	if _, _, e = st.FamilyPaymentReceipt(ctx, otherParent, own); !errors.Is(e, apperr.ErrNotFound) {
		t.Fatalf("revoked receipt: %v", e)
	}
	if _, e = st.RequestFamilyPayment(ctx, otherParent, relationID, request(8)); !errors.Is(e, apperr.ErrNotFound) {
		t.Fatalf("revoked guardian should not submit: %v", e)
	}
	check(7, 7*price, 0)

	// Separate relation ledgers even when the guardian or the learner is shared.
	sibling := user("Second child", domain.RoleStudent, 1006)
	siblingRelation := uuid()
	exec(`insert into relations(id,organization_id,tutor_id,student_id,status) values($1,$2,$3,$4,'active')`,
		siblingRelation, DefaultOrganizationID, tutor.ID, sibling.ID)
	exec(`insert into guardian_links(organization_id,student_id,guardian_id,guardian_email,token_hash,status,accepted_at)
		values($1,$2,$3,$4,'fixture-sibling','active',clock_timestamp())`, DefaultOrganizationID, sibling.ID, parent.ID, parent.Email)
	for _, child := range []domain.User{student, sibling} {
		accounts, e := st.FamilyBillingAccounts(ctx, parent, child.ID)
		must(e)
		other := 0
		for _, account := range accounts {
			if account.RelationID == relationID {
				if child.ID != student.ID {
					t.Fatal("sibling saw another child's account")
				}
				continue
			}
			other++
			if account.Balance != 0 || account.Remaining != 0 || account.Unpaid != 0 {
				t.Fatal("credit leaked to another relationship")
			}
		}
		if other != 1 {
			t.Fatalf("want one independent account, got %d", other)
		}
	}

	// Repricing must not revalue a confirmed package.
	currentPlan, err := st.GetTutorPlan(ctx, tutor)
	must(err)
	currentPlan.Students[0].PriceKopecks = 150000
	_, err = st.SaveTutorPlan(ctx, tutor, currentPlan)
	must(err)
	check(7, 7*price, 0)
	// A pre-migration overdraw must never silently consume a new transfer.
	for i := 0; i < 8; i++ {
		exec(`insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,starts_at,ends_at,status,created_by)
 values($1,$2,$3,$4,$5,'Historical',now()+$6*interval '1 day',now()+$6*interval '1 day'+interval '1 hour','completed',$4)`, uuid(), DefaultOrganizationID, relationID, tutor.ID, student.ID, 100+i)
	}
	check(-1, 0, 0)
	legacy := request(41)
	legacy.Lessons = 4
	legacy.ExpectedPriceKopecks = 150000
	pid, err := st.RequestFamilyPayment(ctx, student, relationID, legacy)
	must(err)
	err = st.ReconcilePayment(ctx, tutor, pid, domain.PaymentDecision{Status: "confirmed", Received: 600000, Credited: 4})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("unreconciled historical debt consumed new payment: %v", err)
	}
	check(-1, 0, 0)
	must(st.ReconcilePayment(ctx, tutor, pid, domain.PaymentDecision{Status: "rejected", Reason: "Review historical balance"}))
}
