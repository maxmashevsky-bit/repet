package domain

import "time"

type LessonWorkflow struct {
	Relation        string `json:"-"`
	Student         string `json:"-"`
	Balance         int    `json:"balance"`
	NextPrice       int64  `json:"next_kopecks"`
	Tariff          int64  `json:"tariff_kopecks"`
	Pending         int64  `json:"-"`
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
