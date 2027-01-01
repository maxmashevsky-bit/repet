package domain

import (
	"strings"
	"unicode/utf8"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/platform"
)

func (decision *PaymentDecision) ValidateReconciliation(role Role, id string) error {
	if role != RoleTutor {
		return apperr.ErrForbidden
	}
	decision.Reason = strings.TrimSpace(decision.Reason)
	if !platform.ValidUUID(id) || utf8.RuneCountInString(decision.Reason) > 240 {
		return apperr.ErrBadRequest
	}
	switch decision.Status {
	case "confirmed":
		if decision.Credited < 1 || decision.Credited > 1000 || decision.Received < int64(decision.Credited) ||
			decision.Received > 1000000000000 || decision.Settle < 0 || decision.Settle > decision.Credited {
			return apperr.ErrBadRequest
		}
	case "rejected":
		if decision.Reason == "" || decision.Credited != 0 || decision.Received != 0 || decision.Settle != 0 {
			return apperr.ErrBadRequest
		}
	default:
		return apperr.ErrBadRequest
	}
	return nil
}
