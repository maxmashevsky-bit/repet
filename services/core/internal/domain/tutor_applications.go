package domain

import "time"

// TutorApplicationNoticeVersion identifies the disclosure for guest applications.
const TutorApplicationNoticeVersion = "2026-12-29-draft.1"
const TutorApplicationNoticePath = "/privacy#tutor-application"

type TelegramApplicationAccess string

const (
	TelegramApplicationFull   TelegramApplicationAccess = "full"
	TelegramApplicationRead   TelegramApplicationAccess = "read"
	TelegramApplicationSignal TelegramApplicationAccess = "signal"
)

func (a TelegramApplicationAccess) AllowsDetails() bool {
	return a.AllowsChanges() || a == TelegramApplicationRead
}

func (a TelegramApplicationAccess) AllowsChanges() bool {
	return a == TelegramApplicationFull || a == ""
}

type TutorApplicationConsent struct {
	Version string
	Channel string
}

type TutorApplicationFields struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Goal    string `json:"goal"`
	Grade   string `json:"grade"`
	Note    string `json:"note"`
}

type TutorApplication struct {
	ID string `json:"id"`
	TutorApplicationFields
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type TutorApplicationPage struct {
	Applications []TutorApplication `json:"applications"`
	NewCount     int                `json:"new_count"`
	NextOffset   *int               `json:"next_offset"`
}

func TutorApplicationGoalLabel(goal string) string {
	switch goal {
	case "school":
		return "Школьная программа"
	case "oge":
		return "Подготовка к ОГЭ"
	case "ege":
		return "Подготовка к ЕГЭ"
	case "other":
		return "Другая цель"
	default:
		return ""
	}
}
