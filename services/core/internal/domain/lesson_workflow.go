package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"tutor-platform/services/core/internal/apperr"
)

type LessonWorkflow struct {
	Relation        string `json:"-"`
	Student         string `json:"-"`
	Balance         int    `json:"balance"`
	NextPrice       int64  `json:"next_kopecks"`
	Tariff          int64  `json:"tariff_kopecks"`
	Pending         int64  `json:"-"`
	Unpaid          int    `json:"unpaid"`
	Charge          string `json:"charge"`
	Amount          int64  `json:"amount_kopecks"`
	HomeworkSkipped bool   `json:"homework_skipped"`

	Status           string     `json:"status"`
	StartedAt        *time.Time `json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at"`
	Topic            string     `json:"topic"`
	HomeworkSentAt   *time.Time `json:"homework_sent_at"`
	HomeworkDueAt    *time.Time `json:"homework_due_at"`
	Revision         int        `json:"revision"`
	ScheduledStartAt time.Time  `json:"scheduled_start_at"`
	ScheduledEndAt   time.Time  `json:"scheduled_end_at"`
}

type LessonWorkflowInput struct {
	Free            bool   `json:"free"`
	ExpectedBalance *int   `json:"expected_balance"`
	ExpectedKind    string `json:"expected_kind"`
	ExpectedAmount  *int64 `json:"expected_kopecks"`

	Action   string     `json:"action"`
	Topic    string     `json:"topic,omitempty"`
	Revision *int       `json:"revision"`
	StartsAt *time.Time `json:"starts_at,omitempty"`
	EndsAt   *time.Time `json:"ends_at,omitempty"`
}

func (current LessonWorkflow) Advance(input LessonWorkflowInput, now time.Time) (LessonWorkflow, error) {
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
