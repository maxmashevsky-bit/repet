package store

import (
	"context"
	_ "embed"
	"log/slog"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

//go:embed lesson_reminders.sql
var dueLessonRemindersSQL string

//go:embed upcoming_billing.sql
var billingReminderSQL string

//go:embed debt_reminders.sql
var debtReminderSQL string

//go:embed homework_reminders.sql
var homeworkReminderSQL string

// EnqueueLessonReminders writes due events to the same inbox used by the web app.
func (s *Store) EnqueueLessonReminders(ctx context.Context, now time.Time) error {
	day, err := lessonReminderDate(now)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, dueLessonRemindersSQL+`
		insert into notifications (id, organization_id, user_id, title, body, href, idempotency_key)
		select gen_random_uuid(), organization_id, recipient, title, left(body, 300), href, 'lesson-reminder:' || event_key
		from reminders r
		where not exists (select from notifications n where n.user_id=r.recipient and n.idempotency_key='lesson-reminder:' || r.event_key)
		on conflict (user_id, idempotency_key) do nothing`, now, day, nil, nil)
	if err == nil {
		_, err = s.db.Exec(ctx, billingReminderSQL, now)
	}
	if err == nil {
		_, err = s.db.Exec(ctx, homeworkReminderSQL, now)
	}
	if err == nil {
		_, err = s.db.Exec(ctx, debtReminderSQL, now)
	}
	return err
}

type TutorLessonReminder struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Href  string `json:"href"`
}

func (s *Store) TutorLessonReminders(ctx context.Context, actor domain.User, now time.Time, offset int) (domain.CatalogPage[TutorLessonReminder], error) {
	var empty domain.CatalogPage[TutorLessonReminder]
	if actor.Role != domain.RoleTutor {
		return empty, apperr.ErrForbidden
	}
	if offset < 0 || offset > 100000 {
		return empty, apperr.ErrBadRequest
	}
	day, err := lessonReminderDate(now)
	if err != nil {
		return empty, err
	}
	return catalogJSON[domain.CatalogPage[TutorLessonReminder]](ctx, s.db, dueLessonRemindersSQL+`, tutor_items as (
		select event_key as id,title,href
		from reminders where recipient=$3 and organization_id=$4
		and (event_key like 'topic:%' or event_key like 'homework:%' or event_key like 'morning:%')
	) select jsonb_build_object('items',coalesce((select jsonb_agg(to_jsonb(i) order by id desc)
		from (select * from tutor_items order by id desc limit 20 offset $5) i),'[]'::jsonb),
		'total',(select count(*) from tutor_items),'limit',20,'offset',$5::int)`, now, day, actor.ID, actor.OrganizationID, offset)
}

func lessonReminderDate(now time.Time) (string, error) {
	moscow, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return "", err
	}
	return now.In(moscow).Format(time.DateOnly), nil
}

func (s *Store) RunLessonReminders(ctx context.Context, log *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		started := time.Now()
		checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := s.EnqueueLessonReminders(checkCtx, started)
		cancel()
		s.recordBackgroundJob(lessonReminders, started, err)
		if err != nil && ctx.Err() == nil {
			log.Error("lesson reminder check failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
