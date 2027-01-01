package domain

import (
	"strings"
	"unicode/utf8"

	"tutor-platform/services/core/internal/apperr"
)

type RefundResolution struct {
	Decision        string `json:"decision"`
	ReturnedKopecks int64  `json:"returned_kopecks"`
	Reason          string `json:"reason"`
}

func (r RefundResolution) Validate() error {
	if strings.TrimSpace(r.Reason) == "" || utf8.RuneCountInString(r.Reason) > 500 {
		return apperr.ErrBadRequest
	}
	switch r.Decision {
	case "returned":
		if r.ReturnedKopecks <= 0 {
			return apperr.ErrBadRequest
		}
	case "declined":
		if r.ReturnedKopecks != 0 {
			return apperr.ErrBadRequest
		}
	default:
		return apperr.ErrBadRequest
	}
	return nil
}
