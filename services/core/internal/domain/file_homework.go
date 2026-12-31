package domain

import "time"

type HomeworkQuestion struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Prompt string `json:"prompt"`
	Key    string `json:"key,omitempty"`
}

type HomeworkDocument struct {
	Title     string             `json:"title"`
	Note      string             `json:"note"`
	First     int                `json:"first"`
	Questions []HomeworkQuestion `json:"questions"`
}

type HomeworkFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
}

type HomeworkIssueDraft struct {
	DueAt      *time.Time `json:"due_at,omitempty"`
	StudentIDs []string   `json:"student_ids,omitempty"`
}

type HomeworkTemplate struct {
	ID        string             `json:"id"`
	Revision  int                `json:"revision"`
	Document  HomeworkDocument   `json:"document"`
	Settings  HomeworkIssueDraft `json:"settings"`
	File      *HomeworkFile      `json:"file,omitempty"`
	InLibrary bool               `json:"in_library"`
	UpdatedAt time.Time          `json:"updated_at"`
}

type HomeworkTemplateInput struct {
	Document   HomeworkDocument   `json:"document"`
	Settings   HomeworkIssueDraft `json:"settings"`
	Revision   int                `json:"revision"`
	Library    bool               `json:"library"`
	RemoveFile bool               `json:"remove_file"`
}

type HomeworkIssueInput struct {
	Revision   int       `json:"revision"`
	StudentIDs []string  `json:"student_ids"`
	LessonID   string    `json:"lesson_id"`
	DueAt      time.Time `json:"due_at"`
	RequestID  string    `json:"request_id"`
}

type HomeworkAnswers struct {
	Answers map[string]string `json:"answers,omitempty"`
	Written map[string]string `json:"written,omitempty"`
	Comment string            `json:"comment,omitempty"`
	Discuss []string          `json:"discuss,omitempty"`
	Files   []HomeworkFile    `json:"files,omitempty"`
}

type HomeworkDraftInput struct {
	Revision int               `json:"revision"`
	Attempt  int               `json:"attempt"`
	Answers  map[string]string `json:"answers"`
	Written  map[string]string `json:"written"`
	Comment  string            `json:"comment"`
	Discuss  []string          `json:"discuss"`
	FileIDs  []string          `json:"file_ids"`
}

type HomeworkSubmitInput struct {
	Revision  int    `json:"revision"`
	Attempt   int    `json:"attempt"`
	RequestID string `json:"request_id"`
}

type HomeworkTestItem struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Answer string `json:"answer"`
	Key    string `json:"key"`
	Status string `json:"status"`
}

type HomeworkTestResult struct {
	Correct int                `json:"correct"`
	Total   int                `json:"total"`
	Items   []HomeworkTestItem `json:"items"`
}

type HomeworkMark struct {
	Status  string `json:"status"`
	Comment string `json:"comment"`
	Score   *int   `json:"score,omitempty"`
}

type HomeworkReport struct {
	Text  string                  `json:"text"`
	Marks map[string]HomeworkMark `json:"marks"`
}

type HomeworkReportInput struct {
	Attempt  int            `json:"attempt"`
	Revision int            `json:"revision"`
	Publish  bool           `json:"publish"`
	Report   HomeworkReport `json:"report"`
}

type HomeworkAttempt struct {
	Number         int                 `json:"number"`
	Submission     HomeworkAnswers     `json:"submission"`
	Test           *HomeworkTestResult `json:"test,omitempty"`
	Report         *HomeworkReport     `json:"report,omitempty"`
	ReportDraft    *HomeworkReport     `json:"report_draft,omitempty"`
	ReportRevision int                 `json:"report_revision,omitempty"`
	SubmittedAt    time.Time           `json:"submitted_at"`
	PublishedAt    *time.Time          `json:"published_at,omitempty"`
}

type FileHomework struct {
	ID        string            `json:"id"`
	Status    string            `json:"status"`
	DueAt     time.Time         `json:"due_at"`
	Document  HomeworkDocument  `json:"document"`
	Condition *HomeworkFile     `json:"condition,omitempty"`
	Draft     *HomeworkAnswers  `json:"draft,omitempty"`
	Revision  int               `json:"revision"`
	Attempt   int               `json:"attempt"`
	History   []HomeworkAttempt `json:"history"`
}
