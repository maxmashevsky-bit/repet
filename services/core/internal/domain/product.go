package domain

import "time"

type Conversation struct {
	GuardianGrantID string     `json:"guardian_grant_id,omitempty"`
	GuardianID      string     `json:"guardian_id,omitempty"`
	GuardianName    string     `json:"guardian_name,omitempty"`
	RelationID      string     `json:"relation_id,omitempty"`
	ID              string     `json:"id"`
	TutorID         string     `json:"tutor_id"`
	TutorName       string     `json:"tutor_name"`
	StudentID       string     `json:"student_id"`
	StudentName     string     `json:"student_name"`
	LastMessage     string     `json:"last_message"`
	LastMessageAt   *time.Time `json:"last_message_at,omitempty"`
	UnreadCount     int        `json:"unread_count"`
	CreatedAt       time.Time  `json:"created_at"`
	Muted           bool       `json:"muted,omitempty"`
}

type MessageQuote struct {
	ID       string `json:"id"`
	Sequence int64  `json:"sequence"`
	AuthorID string `json:"author_id"`
	Body     string `json:"body"`
}

type Message struct {
	Reply          *MessageQuote   `json:"reply,omitempty"`
	Attachment     *ChatAttachment `json:"attachment,omitempty"`
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	AuthorID       string          `json:"author_id"`
	Body           string          `json:"body"`
	CreatedAt      time.Time       `json:"created_at"`
	Sequence       int64           `json:"sequence"`
}

type MessageReferenceUpdate struct {
	ID         string          `json:"id"`
	Attachment *ChatAttachment `json:"attachment"`
}

type ConversationMessages struct {
	PeerReadSequence int64                    `json:"peer_read_sequence,omitempty"`
	Messages         []Message                `json:"messages"`
	References       []MessageReferenceUpdate `json:"references,omitempty"`
}

type AssignmentFileInput struct {
	Filename string
	Data     []byte
}

type AssignmentFile struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	ContentType  string `json:"content_type"`
	Size         int    `json:"size"`
	SHA256       string `json:"sha256"`
	SourceSHA256 string `json:"source_sha256,omitempty"`
	Purpose      string `json:"purpose"`
}

type Assignment struct {
	Files              []AssignmentFile    `json:"files,omitempty"`
	HTML               *HTMLAssignment     `json:"html,omitempty"`
	Kind               string              `json:"kind"`
	Material           *AssignmentMaterial `json:"material,omitempty"`
	ID                 string              `json:"id"`
	TutorID            string              `json:"tutor_id"`
	StudentID          string              `json:"student_id"`
	StudentName        string              `json:"student_name"`
	Title              string              `json:"title"`
	Subject            string              `json:"subject"`
	Topic              string              `json:"topic"`
	Body               string              `json:"body"`
	Status             string              `json:"status"`
	DueAt              time.Time           `json:"due_at"`
	MaxScore           int                 `json:"max_score"`
	Score              *int                `json:"score,omitempty"`
	Feedback           string              `json:"feedback"`
	Answer             string              `json:"answer"`
	SubmissionRevision int64               `json:"submission_revision"`
	ReadOnly           bool                `json:"read_only,omitempty"`
	CreatedAt          time.Time           `json:"created_at"`
}

type DashboardAssignment struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	StudentName string    `json:"student_name,omitempty"`
	Topic       string    `json:"topic,omitempty"`
	Status      string    `json:"status"`
	DueAt       time.Time `json:"due_at"`
	MaxScore    int       `json:"max_score,omitempty"`
	Score       *int      `json:"score,omitempty"`
	Started     bool      `json:"started,omitempty"`
}

type AssignmentCard struct {
	ID                 string    `json:"id"`
	Kind               string    `json:"kind"`
	Title              string    `json:"title"`
	StudentName        string    `json:"student_name"`
	Topic              string    `json:"topic"`
	Status             string    `json:"status"`
	DueAt              time.Time `json:"due_at"`
	SubmissionRevision int64     `json:"submission_revision"`
	HasHTML            bool      `json:"has_html,omitempty"`
}

type DashboardAssignments struct {
	Open        *DashboardAssignment  `json:"open,omitempty"`
	Checked     *DashboardAssignment  `json:"checked,omitempty"`
	Review      []DashboardAssignment `json:"review"`
	ReviewTotal int                   `json:"review_total"`
}

type Notification struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Href      string     `json:"href"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type NotificationSummary struct {
	Unread  int    `json:"unread"`
	Version string `json:"version"`
}

type RosterUpdates struct {
	Version       string
	Relations     *[]Relation
	Conversations *[]Conversation
}

type ChatUpdates struct {
	ListVersion         string                `json:"list_version"`
	Conversations       *[]Conversation       `json:"conversations,omitempty"`
	Thread              *ConversationMessages `json:"thread,omitempty"`
	NotificationSummary NotificationSummary   `json:"notification_summary"`
}
