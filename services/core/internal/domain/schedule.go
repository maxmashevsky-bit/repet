package domain

import (
	"time"

	"tutor-platform/services/core/internal/apperr"
)

type CalendarLessonsPage struct {
	Lessons    []Lesson `json:"lessons"`
	HasMore    bool     `json:"has_more"`
	NextOffset int      `json:"next_offset"`
}

func ValidateCalendarRange(from, to time.Time, offset int) error {
	if from.IsZero() || to.IsZero() || !to.After(from) || to.Sub(from) > 93*24*time.Hour || offset < 0 || offset > 100000 {
		return apperr.ErrBadRequest
	}
	return nil
}
