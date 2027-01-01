package application

import (
	"context"
	"time"

	"tutor-platform/services/core/internal/domain"
)

type scheduleRepository interface {
	ListCalendarLessons(context.Context, domain.User, time.Time, time.Time, int) (domain.CalendarLessonsPage, error)
	CreateLesson(context.Context, domain.User, string, string, time.Time, time.Time) (domain.Lesson, error)
}

type Schedule struct{ repository scheduleRepository }

func NewSchedule(repository scheduleRepository) Schedule { return Schedule{repository: repository} }

func (s Schedule) List(ctx context.Context, actor domain.User, from, to time.Time, offset int) (domain.CalendarLessonsPage, error) {
	if err := domain.ValidateCalendarRange(from, to, offset); err != nil {
		return domain.CalendarLessonsPage{}, err
	}
	return s.repository.ListCalendarLessons(ctx, actor, from, to, offset)
}

func (s Schedule) Book(ctx context.Context, actor domain.User, relationID, title string, startsAt, endsAt time.Time) (domain.Lesson, error) {
	return s.repository.CreateLesson(ctx, actor, relationID, title, startsAt, endsAt)
}
