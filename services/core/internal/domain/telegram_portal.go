package domain

import "time"

type TelegramRecord struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Details string     `json:"details,omitempty"`
	Status  string     `json:"status,omitempty"`
	At      *time.Time `json:"at,omitempty"`
}

const TelegramRecordsPageSize = 8

type TelegramRecords struct {
	Items      []TelegramRecord `json:"items"`
	Student    string           `json:"student,omitempty"`
	Timezone   string           `json:"timezone"`
	NextOffset *int             `json:"next_offset,omitempty"`
}

type TelegramMenu struct {
	Student    bool `json:"student"`
	Guardian   bool `json:"guardian"`
	Tutor      bool `json:"tutor"`
	TutorReady bool `json:"tutor_ready"`
}

type TelegramReceiptTarget struct {
	RelationID  string `json:"relation_id"`
	StudentName string `json:"student_name"`
	TutorName   string `json:"tutor_name"`
}

type TelegramReceiptTargets struct {
	Items      []TelegramReceiptTarget `json:"items"`
	NextOffset *int                    `json:"next_offset,omitempty"`
}

type TelegramReceiptAction struct {
	Action     string `json:"action"`
	RelationID string `json:"relation_id,omitempty"`
	DraftID    string `json:"draft_id,omitempty"`
	Lessons    int    `json:"lessons,omitempty"`
	FileID     string `json:"file_id,omitempty"`
	Filename   string `json:"filename,omitempty"`
	Receipt    []byte `json:"receipt,omitempty"`
}

type TelegramReceiptDraft struct {
	ID          string `json:"id"`
	RelationID  string `json:"relation_id"`
	StudentName string `json:"student_name"`
	TutorName   string `json:"tutor_name"`
	Lessons     int    `json:"lessons"`
	Price       int64  `json:"price_kopecks"`
	FileID      string `json:"file_id,omitempty"`
	Filename    string `json:"filename,omitempty"`
	PaymentID   string `json:"payment_id,omitempty"`
}
