package domain

import "time"

type FamilyBillingAccount struct {
	Remaining int64 `json:"remaining_kopecks"`
	Unpaid    int   `json:"unpaid"`
	Debt      int64 `json:"debt_kopecks"`
	Pending   int64 `json:"pending_kopecks"`
	BillingSettings
	History []LedgerRow `json:"history"`

	RelationID      string     `json:"relation_id"`
	TutorName       string     `json:"tutor_name"`
	PriceKopecks    *int64     `json:"price_kopecks"`
	CreditedLessons int        `json:"credited_lessons"`
	UsedLessons     int        `json:"used_lessons"`
	Balance         int        `json:"balance"`
	StartedAt       *time.Time `json:"started_at"`
}
type FamilyPayment struct {
	RefundRequested bool   `json:"refund_requested,omitempty"`
	Declared        *int64 `json:"declared_kopecks"`
	Received        *int64 `json:"received_kopecks"`
	Credited        *int   `json:"credited_lessons"`
	Reason          string `json:"decision_reason"`
	Settle          int    `json:"settle_count"`

	ID           string     `json:"id"`
	Lessons      int        `json:"lessons"`
	PriceKopecks int64      `json:"price_kopecks"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
}
type FamilyPaymentInput struct {
	Declared *int64 `json:"declared_kopecks"`

	RequestID            string `json:"request_id"`
	Lessons              int    `json:"lessons"`
	ExpectedPriceKopecks int64  `json:"expected_price_kopecks"`
	Filename             string `json:"filename"`
	Receipt              []byte `json:"receipt"`
}

type PendingFamilyPayment struct {
	Payer   string `json:"payer_name"`
	Unpaid  int    `json:"unpaid"`
	Balance int    `json:"balance"`

	FamilyPayment
	RelationID  string `json:"relation_id"`
	StudentName string `json:"student_name"`
}

type PaymentDecision struct {
	ExpectedBalance *int   `json:"expected_balance"`
	ExpectedUnpaid  *int   `json:"expected_unpaid"`
	Status          string `json:"status"`
	Received        int64  `json:"received_kopecks"`
	Credited        int    `json:"credited_lessons"`
	Reason          string `json:"decision_reason"`
	Settle          int    `json:"settle_count"`
}
type BillingSettings struct {
	SelfPayment  bool   `json:"self_payment"`
	Instructions string `json:"payment_instructions"`
	Revision     *int   `json:"billing_revision"`
}
type LedgerRow struct {
	LessonID string    `json:"lesson_id"`
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	Amount   int64     `json:"amount_kopecks"`
}
