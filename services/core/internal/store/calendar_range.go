package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const CalendarPageSize = 100

type CalendarLessonsPage = domain.CalendarLessonsPage

// ListCalendarLessons lists the actor's visible lessons starting in [from, to).
func (s *Store) ListCalendarLessons(ctx context.Context, actor domain.User, from, to time.Time, offset int) (CalendarLessonsPage, error) {
	if err := domain.ValidateCalendarRange(from, to, offset); err != nil {
		return CalendarLessonsPage{}, err
	}
	if !actor.Role.Valid() || !platform.ValidUUID(actor.ID) || !platform.ValidUUID(actor.OrganizationID) {
		return CalendarLessonsPage{}, apperr.ErrForbidden
	}
	rows, err := s.db.Query(ctx, `
		select id::text, relation_id::text, tutor_id::text, student_id::text, title, starts_at, ends_at, status, created_at
		from lessons
		where organization_id=$1 and ($2='admin' or tutor_id=$3 or student_id=$3)
		  and starts_at >= $4 and starts_at < $5
		order by starts_at, id
		limit 101 offset $6
	`, actor.OrganizationID, string(actor.Role), actor.ID, from, to, offset)
	if err != nil {
		return CalendarLessonsPage{}, err
	}
	defer rows.Close()
	page := CalendarLessonsPage{Lessons: make([]domain.Lesson, 0, CalendarPageSize)}
	for rows.Next() {
		var lesson domain.Lesson
		if err := rows.Scan(&lesson.ID, &lesson.RelationID, &lesson.TutorID, &lesson.StudentID, &lesson.Title, &lesson.StartsAt, &lesson.EndsAt, &lesson.Status, &lesson.CreatedAt); err != nil {
			return CalendarLessonsPage{}, err
		}
		if len(page.Lessons) == CalendarPageSize {
			page.HasMore = true
			break
		}
		page.Lessons = append(page.Lessons, lesson)
	}
	page.NextOffset = offset + len(page.Lessons)
	return page, rows.Err()
}

// A short organization-scoped lock also covers bulk planning, which can book
// multiple students in one transaction. Reads and billing do not take it.
func lockCalendarWrites(ctx context.Context, tx pgx.Tx, organizationID string) error {
	_, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1, 34763))", organizationID)
	return err
}

func checkAvailableLessonSlot(ctx context.Context, tx pgx.Tx, organizationID, tutorID, studentID, lessonID string, start, end time.Time) error {
	var occupied bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from lessons
		where organization_id=$1 and (tutor_id=$2 or student_id=$3) and id<>$4
		and starts_at<$6 and ends_at>$5 and status='scheduled')`,
		organizationID, tutorID, studentID, lessonID, start, end).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return apperr.ErrConflict
	}
	return nil
}
