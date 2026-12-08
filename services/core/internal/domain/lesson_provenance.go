package domain

import "time"

type LessonProvenance struct {
	SourceLessonID      string    `json:"source_lesson_id"`
	SourceVersionID     string    `json:"source_version_id"`
	SourceVersionNumber int       `json:"source_version_number"`
	OriginalAuthorID    string    `json:"original_author_id"`
	OriginalAuthorName  string    `json:"original_author_name"`
	SourceTitle         string    `json:"source_title"`
	License             string    `json:"license"`
	CreatedAt           time.Time `json:"created_at"`
}
