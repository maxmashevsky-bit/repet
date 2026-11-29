package store

import (
	"context"
	"errors"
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
	       l.homework_sent_at,l.homework_due_at,l.workflow_revision
	from lessons l join relations r on r.id=l.relation_id and r.organization_id=l.organization_id
	  and r.tutor_id=l.tutor_id and r.student_id=l.student_id and r.status='active'
	where l.id=$1 and l.organization_id=$2 and l.tutor_id=$3`

func scanLessonWorkflow(row pgx.Row) (domain.LessonWorkflow, error) {
	var w domain.LessonWorkflow
	err := row.Scan(&w.Status, &w.StartedAt, &w.FinishedAt, &w.Topic, &w.HomeworkSentAt, &w.HomeworkDueAt, &w.Revision)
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
	return scanLessonWorkflow(s.db.QueryRow(ctx, lessonWorkflowQuery, lessonID, actor.OrganizationID, actor.ID))
}

func advanceLessonWorkflow(current domain.LessonWorkflow, input domain.LessonWorkflowInput, now time.Time) (domain.LessonWorkflow, error) {
	if input.Revision == nil || *input.Revision < 0 || (input.Action != "topic" && input.Topic != "") {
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
	case "topic":
		topic := strings.TrimSpace(input.Topic)
		if topic == "" || utf8.RuneCountInString(topic) > 500 {
			return current, apperr.ErrBadRequest
		}
		if current.StartedAt == nil || current.Status == "cancelled" {
			return current, apperr.ErrInvalidState
		}
		current.Topic = topic
	case "homework_sent", "homework_later":
		if current.Status != "completed" || current.FinishedAt == nil || current.HomeworkSentAt != nil {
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
	_, err = tx.Exec(ctx, `update lessons set status=$2,actual_started_at=$3,actual_finished_at=$4,session_topic=$5,homework_sent_at=$6,homework_due_at=$7,workflow_revision=$8 where id=$1`,
		lessonID, next.Status, next.StartedAt, next.FinishedAt, next.Topic, next.HomeworkSentAt, next.HomeworkDueAt, next.Revision)
	if err != nil {
		return domain.LessonWorkflow{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.LessonWorkflow{}, err
	}
	s.recordAudit(ctx, actor, "lesson."+input.Action, "lesson", lessonID, nil)
	return next, nil
}
