package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const lessonWorkflowQuery = `
	select l.status,l.actual_started_at,l.actual_finished_at,l.session_topic,
	       l.homework_sent_at,l.homework_due_at,l.workflow_revision,l.starts_at,l.ends_at,l.relation_id,l.student_id,l.homework_skipped,
 coalesce((select kind from lesson_billing_entries where lesson_id=l.id),''),coalesce((select amount_kopecks from lesson_billing_entries where lesson_id=l.id),0)
	from lessons l join relations r on r.id=l.relation_id and r.organization_id=l.organization_id
	  and r.tutor_id=l.tutor_id and r.student_id=l.student_id and r.status='active'
	where l.id=$1 and l.organization_id=$2 and l.tutor_id=$3`

func scanLessonWorkflow(row pgx.Row) (domain.LessonWorkflow, error) {
	var w domain.LessonWorkflow
	err := row.Scan(&w.Status, &w.StartedAt, &w.FinishedAt, &w.Topic, &w.HomeworkSentAt, &w.HomeworkDueAt, &w.Revision, &w.ScheduledStartAt, &w.ScheduledEndAt, &w.Relation, &w.Student, &w.HomeworkSkipped, &w.Charge, &w.Amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, apperr.ErrNotFound
	}
	return w, err
}

func validateWorkflowActor(actor domain.User, lessonID string) error {
	if actor.Role != domain.RoleTutor {
		return apperr.ErrForbidden
	}
	if !platform.ValidUUID(lessonID) {
		return apperr.ErrBadRequest
	}
	return nil
}

func (s *Store) GetLessonWorkflow(ctx context.Context, actor domain.User, lessonID string) (domain.LessonWorkflow, error) {
	if err := validateWorkflowActor(actor, lessonID); err != nil {
		return domain.LessonWorkflow{}, err
	}
	w, err := scanLessonWorkflow(s.db.QueryRow(ctx, lessonWorkflowQuery, lessonID, actor.OrganizationID, actor.ID))
	if err == nil {
		err = chargePreview(ctx, s.db, w.Relation, &w)
	}
	return w, err
}

func advanceLessonWorkflow(current domain.LessonWorkflow, input domain.LessonWorkflowInput, now time.Time) (domain.LessonWorkflow, error) {
	if input.Revision == nil || *input.Revision < 0 || (input.Action != "topic" && input.Topic != "") ||
		(input.Action != "reschedule" && (input.StartsAt != nil || input.EndsAt != nil)) {
		return current, apperr.ErrBadRequest
	}
	if current.Revision != *input.Revision {
		return current, apperr.ErrConflict
	}
	switch input.Action {
	case "start":
		if current.Status != "scheduled" || current.StartedAt != nil {
			return current, apperr.ErrInvalidState
		}
		current.StartedAt = &now
	case "finish":
		if current.Status != "scheduled" || current.StartedAt == nil {
			return current, apperr.ErrInvalidState
		}
		current.Status = "completed"
		current.FinishedAt = &now
		due := now.Add(3 * time.Hour)
		current.HomeworkDueAt = &due
	case "reschedule", "cancel":
		if current.Status != "scheduled" || current.StartedAt != nil {
			return current, apperr.ErrInvalidState
		}
		if input.Action == "cancel" {
			current.Status = "cancelled"
		} else {
			if input.StartsAt == nil || input.EndsAt == nil || !input.StartsAt.After(now) || !input.EndsAt.After(*input.StartsAt) {
				return current, apperr.ErrBadRequest
			}
			current.ScheduledStartAt, current.ScheduledEndAt = *input.StartsAt, *input.EndsAt
		}
	case "topic":
		topic := strings.TrimSpace(input.Topic)
		if topic == "" || utf8.RuneCountInString(topic) > 500 {
			return current, apperr.ErrBadRequest
		}
		if current.StartedAt == nil || current.Status == "cancelled" {
			return current, apperr.ErrInvalidState
		}
		current.Topic = topic
	case "homework_none":
		if current.Status != "completed" || current.FinishedAt == nil || current.HomeworkSentAt != nil || current.HomeworkSkipped {
			return current, apperr.ErrInvalidState
		}
		current.HomeworkSkipped = true
		current.HomeworkDueAt = nil
	case "homework_sent", "homework_later":
		if current.Status != "completed" || current.FinishedAt == nil || current.HomeworkSentAt != nil || current.HomeworkSkipped {
			return current, apperr.ErrInvalidState
		}
		if input.Action == "homework_sent" {
			current.HomeworkSentAt = &now
			current.HomeworkDueAt = nil
		} else {
			due := now.Add(30 * time.Minute)
			current.HomeworkDueAt = &due
		}
	default:
		return current, apperr.ErrBadRequest
	}
	current.Revision++
	return current, nil
}

func (s *Store) ChangeLessonWorkflow(ctx context.Context, actor domain.User, lessonID string, input domain.LessonWorkflowInput) (domain.LessonWorkflow, error) {
	if err := validateWorkflowActor(actor, lessonID); err != nil {
		return domain.LessonWorkflow{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.LessonWorkflow{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanLessonWorkflow(tx.QueryRow(ctx, lessonWorkflowQuery+" for update of l for share of r", lessonID, actor.OrganizationID, actor.ID))
	if err != nil {
		return domain.LessonWorkflow{}, err
	}
	next, err := advanceLessonWorkflow(current, input, time.Now().UTC())
	if err != nil {
		return domain.LessonWorkflow{}, err
	}
	if input.Action == "start" || input.Action == "finish" {
		if err = recordLesson(ctx, tx, actor, lessonID, &next, input); err != nil {
			return domain.LessonWorkflow{}, err
		}
	} else if err = chargePreview(ctx, tx, next.Relation, &next); err != nil {
		return domain.LessonWorkflow{}, err
	}
	_, err = tx.Exec(ctx, `update lessons set homework_skipped=$11,status=$2,actual_started_at=$3,actual_finished_at=$4,session_topic=$5,
		homework_sent_at=$6,homework_due_at=$7,workflow_revision=$8,starts_at=$9,ends_at=$10 where id=$1`,
		lessonID, next.Status, next.StartedAt, next.FinishedAt, next.Topic, next.HomeworkSentAt, next.HomeworkDueAt, next.Revision, next.ScheduledStartAt, next.ScheduledEndAt, next.HomeworkSkipped)
	if err != nil {
		return domain.LessonWorkflow{}, err
	}
	if next.Status == "cancelled" || !next.ScheduledStartAt.Equal(current.ScheduledStartAt) || !next.ScheduledEndAt.Equal(current.ScheduledEndAt) {
		if err := notifyLessonScheduleChange(ctx, tx, actor.OrganizationID, lessonID, next); err != nil {
			return domain.LessonWorkflow{}, err
		}
	}
	if err = insertAudit(ctx, tx, actor, "lesson."+input.Action, "lesson", lessonID, nil); err != nil {
		return domain.LessonWorkflow{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.LessonWorkflow{}, err
	}
	return next, nil
}

func notifyLessonScheduleChange(ctx context.Context, tx pgx.Tx, organizationID, lessonID string, lesson domain.LessonWorkflow) error {
	var studentID, timezone string
	if err := tx.QueryRow(ctx, `select l.student_id::text,u.timezone from lessons l join users u on u.id=l.student_id where l.id=$1`, lessonID).Scan(&studentID, &timezone); err != nil {
		return err
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		zone = time.UTC
	}
	title := "Занятие перенесено"
	if lesson.Status == "cancelled" {
		title = "Занятие отменено"
	}
	date := lesson.ScheduledStartAt.In(zone).Format("2006-01-02")
	href := "/calendar?view=day&date=" + date + "&lesson=" + lessonID
	return insertNotification(ctx, tx, organizationID, studentID, title, "Откройте календарь, чтобы посмотреть расписание.", href,
		fmt.Sprintf("lesson:%s:schedule:%d", lessonID, lesson.Revision))
}
