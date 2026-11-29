package store

import (
	"context"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const CalendarPageSize = 100

type CalendarLessonsPage struct {
	Lessons    []domain.Lesson `json:"lessons"`
	HasMore    bool            `json:"has_more"`
	NextOffset int             `json:"next_offset"`
}

func ValidateCalendarRange(from, to time.Time, offset int) error {
	if from.IsZero() || to.IsZero() || !to.After(from) || to.Sub(from) > 93*24*time.Hour || offset < 0 || offset > 100000 {
		return apperr.ErrBadRequest
	}
	return nil
}

// ListCalendarLessons pages only starts in [from, to), preserving ListLessonsPage's ACL.
func (s *Store) ListCalendarLessons(ctx context.Context, actor domain.User, from, to time.Time, offset int) (CalendarLessonsPage, error) {
	if err := ValidateCalendarRange(from, to, offset); err != nil {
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
