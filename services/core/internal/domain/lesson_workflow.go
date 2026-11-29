package domain

import "time"

type LessonWorkflow struct {
	Status         string     `json:"status"`
	StartedAt      *time.Time `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	Topic          string     `json:"topic"`
	HomeworkSentAt *time.Time `json:"homework_sent_at"`
	HomeworkDueAt  *time.Time `json:"homework_due_at"`
	Revision       int        `json:"revision"`
}

type LessonWorkflowInput struct {
	Action   string `json:"action"`
	Topic    string `json:"topic,omitempty"`
	Revision *int   `json:"revision"`
}
