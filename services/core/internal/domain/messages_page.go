package domain

import "time"

type ConversationCursor struct {
	Activity time.Time
	ID       string
}

type MessagesPageQuery struct {
	Search         string
	Kind           string
	After          *ConversationCursor
	ConversationID string
	IncludeHistory bool
}

type MessagesPageData struct {
	Conversations []Conversation        `json:"conversations"`
	NextCursor    string                `json:"next_cursor,omitempty"`
	Selected      *Conversation         `json:"selected,omitempty"`
	Thread        *ConversationMessages `json:"thread,omitempty"`
}

type ChatContext struct {
	Lesson     *ChatContextLesson     `json:"lesson,omitempty"`
	Assignment *ChatContextAssignment `json:"assignment,omitempty"`
	Files      []ChatFile             `json:"files"`
	HasMore    bool                   `json:"has_more"`
	Before     int64                  `json:"before_sequence,omitempty"`
}

type ChatContextLesson struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type ChatContextAssignment struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Status string    `json:"status"`
	DueAt  time.Time `json:"due_at"`
}
