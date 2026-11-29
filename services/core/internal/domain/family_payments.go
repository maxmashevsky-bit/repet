package domain

import "time"

type FamilyBillingAccount struct {
	RelationID      string     `json:"relation_id"`
	TutorName       string     `json:"tutor_name"`
	PriceKopecks    *int64     `json:"price_kopecks"`
	CreditedLessons int        `json:"credited_lessons"`
	UsedLessons     int        `json:"used_lessons"`
	Balance         int        `json:"balance"`
	StartedAt       *time.Time `json:"started_at"`
}
type FamilyPayment struct {
	ID           string     `json:"id"`
	Lessons      int        `json:"lessons"`
	PriceKopecks int64      `json:"price_kopecks"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
}
type FamilyPaymentInput struct {
	RequestID            string `json:"request_id"`
	Lessons              int    `json:"lessons"`
	ExpectedPriceKopecks int64  `json:"expected_price_kopecks"`
	Filename             string `json:"filename"`
	Receipt              []byte `json:"receipt"`
}

type PendingFamilyPayment struct {
	FamilyPayment
	RelationID  string `json:"relation_id"`
	StudentName string `json:"student_name"`
}
