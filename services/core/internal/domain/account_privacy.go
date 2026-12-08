package domain

import "time"

// AccountErasure is the minimum record needed to replay an approved erasure.
// It can be kept outside the database that will be restored.
type AccountErasure struct {
	UserID         string    `json:"user_id"`
	OrganizationID string    `json:"organization_id"`
	AppliedAt      time.Time `json:"applied_at"`
	PolicyVersion  string    `json:"policy_version"`
}
