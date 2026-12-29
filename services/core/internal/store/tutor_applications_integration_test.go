package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestTutorApplicationInboxAndTelegramRetryPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	key, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	email := key + "@example.test"
	ctx := t.Context()
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanup, `delete from tutor_applications where organization_id=$1 and recipient_email=$2`, DefaultOrganizationID, email); err != nil {
			t.Error("could not remove application fixtures")
		}
		if _, err := pool.Exec(cleanup, `delete from tutor_application_telegram_connections where organization_id=$1 and recipient_email=$2`, DefaultOrganizationID, email); err != nil {
			t.Error("could not remove application pairing fixture")
		}
	})
	const chatID int64 = 1234
	fields := domain.TutorApplicationFields{Name: "Мария", Contact: "@maria_test", Goal: "oge", Grade: "9", Note: "Задачи по геометрии"}
	consent := domain.TutorApplicationConsent{Version: domain.TutorApplicationNoticeVersion, Channel: "web"}
	results := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			results <- st.CreateTutorApplication(ctx, strings.ToUpper(email), fields, key, consent, chatID, false)
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Error("concurrent create or replay failed:", err)
		}
	}
	different := fields
	different.Note = "Другой комментарий"
	if err := st.CreateTutorApplication(ctx, email, different, key, consent, chatID, false); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("mismatched replay got %v", err)
	}
	owner, _, err := st.RegisterUser(ctx, email, "Tutor application fixture", "FixturePassword123!", domain.RoleTutor, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update users set email_verified_at=now() where id=$1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	owner.EmailVerified = true
	page, err := st.ListTutorApplications(ctx, owner, 0)
	if err != nil || len(page.Applications) != 1 || page.NewCount != 1 || page.NextOffset != nil {
		t.Fatalf("inbox has %d items and %d new applications: %v", len(page.Applications), page.NewCount, err)
	}
	item := page.Applications[0]
	if item.TutorApplicationFields != fields || item.Status != "new" {
		t.Fatal("stored application differs from the submission")
	}
	other := owner
	other.Email = "other-" + email
	if page, err := st.ListTutorApplications(ctx, other, 0); err != nil || len(page.Applications) != 0 || page.NewCount != 0 {
		t.Fatalf("unrelated tutor received application data: %v", err)
	}
	if _, err := st.UpdateTutorApplicationStatus(ctx, other, item.ID, "booked"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("unrelated tutor got update result %v", err)
	}
	unverified := owner
	unverified.EmailVerified = false
	if _, err := st.ListTutorApplications(ctx, unverified, 0); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("unverified user got inbox result %v", err)
	}
	student := owner
	student.Role = domain.RoleStudent
	if _, err := st.UpdateTutorApplicationStatus(ctx, student, item.ID, "booked"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("student got update result %v", err)
	}
	if updated, err := st.UpdateTutorApplicationStatus(ctx, owner, item.ID, "contacted"); err != nil || updated.Status != "contacted" {
		t.Fatalf("owner could not update status: %v", err)
	}
	var audited bool
	if err := pool.QueryRow(ctx, `select exists(select 1 from audit_events
		where organization_id=$1 and actor_id=$2 and resource_id=$3
		and action='tutor_application.status_updated' and metadata='{"status":"contacted"}'::jsonb)`,
		owner.OrganizationID, owner.ID, item.ID).Scan(&audited); err != nil || !audited {
		t.Fatalf("application status audit: %t, %v", audited, err)
	}
	if page, err := st.ListTutorApplications(ctx, owner, 0); err != nil || len(page.Applications) != 1 || page.NewCount != 0 {
		t.Fatalf("updated inbox has %d items and %d new applications: %v", len(page.Applications), page.NewCount, err)
	}

	unexpected := func(context.Context, domain.TutorApplication) error {
		t.Error("should not send a Telegram job")
		return nil
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID+1, unexpected); worked || err != nil {
		t.Fatalf("job was available to the wrong destination: %t %v", worked, err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, func(context.Context, domain.TutorApplication) error {
		return errors.New("test-only sensitive transport failure")
	}); !worked || err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("failure was not handled safely: %t %v", worked, err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, unexpected); worked || err != nil {
		t.Fatalf("failed job did not wait for retry: %t %v", worked, err)
	}
	if _, err := pool.Exec(ctx, `update tutor_applications
		set telegram_attempts=6, telegram_available_at=clock_timestamp() where id=$1`, item.ID); err != nil {
		t.Fatal("make an older application ready to retry:", err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, func(context.Context, domain.TutorApplication) error {
		return errors.New("chat temporarily unavailable")
	}); !worked || err == nil {
		t.Fatalf("older application did not retry: %t %v", worked, err)
	}
	var stillQueued bool
	if err := pool.QueryRow(ctx, `select telegram_available_at > clock_timestamp() and telegram_delivered_at is null
		from tutor_applications where id=$1`, item.ID).Scan(&stillQueued); err != nil || !stillQueued {
		t.Fatalf("older failed application was dropped: %t %v", stillQueued, err)
	}
	if _, err := pool.Exec(ctx, `update tutor_applications set telegram_available_at=clock_timestamp() where id=$1`, item.ID); err != nil {
		t.Fatal("make the fixture retry due:", err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, func(_ context.Context, application domain.TutorApplication) error {
		if application.ID != item.ID {
			t.Error("queued retry returned a different application")
		}
		return nil
	}); !worked || err != nil {
		t.Fatalf("retry failed: %t %v", worked, err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, unexpected); worked || err != nil {
		t.Fatalf("delivered job remained queued: %t %v", worked, err)
	}
	var delivered bool
	if err := pool.QueryRow(ctx, `select telegram_delivered_at is not null from tutor_applications where id=$1`, item.ID).Scan(&delivered); err != nil || !delivered {
		t.Fatalf("delivery was not recorded: %t %v", delivered, err)
	}

	if err := st.CreateTutorApplication(ctx, email, fields, "", domain.TutorApplicationConsent{Version: domain.TutorApplicationNoticeVersion, Channel: "web"}, 0, true); err != nil {
		t.Fatal("create application before pairing:", err)
	}
	if err := st.CreateTutorApplication(ctx, email, fields, "", domain.TutorApplicationConsent{Version: domain.TutorApplicationNoticeVersion, Channel: "web"}, chatID, false); err != nil {
		t.Fatal("create application queued at the previous destination:", err)
	}
	const pairedChatID = chatID + 2
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, pairedChatID, unexpected); worked || err != nil {
		t.Fatalf("unpaired chat received queued data: %t %v", worked, err)
	}
	if err := st.ConnectTutorApplicationTelegramChat(ctx, email, pairedChatID); err != nil {
		t.Fatal("connect Telegram chat:", err)
	}
	if err := st.ConnectTutorApplicationTelegramChat(ctx, email, pairedChatID+1); err != nil {
		t.Fatal("repeat pairing:", err)
	}
	if actual, err := st.TutorApplicationTelegramChat(ctx, email); err != nil || actual != pairedChatID {
		t.Fatalf("pairing changed destination: %d %v", actual, err)
	}
	if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, chatID, unexpected); worked || err != nil {
		t.Fatalf("previous chat kept a queued application: %t %v", worked, err)
	}
	for range 2 {
		if worked, err := st.ProcessTutorApplicationTelegram(ctx, email, pairedChatID, func(context.Context, domain.TutorApplication) error {
			return nil
		}); !worked || err != nil {
			t.Fatalf("paired chat did not receive a queued application: %t %v", worked, err)
		}
	}
}
