package apperr

import (
	"errors"
	"fmt"
)

var (
	ErrBadRequest                      = errors.New("bad_request")
	ErrUnauthorized                    = errors.New("unauthorized")
	ErrMFARequired                     = errors.New("mfa_required")
	ErrForbidden                       = errors.New("forbidden")
	ErrNotFound                        = errors.New("not_found")
	ErrConflict                        = errors.New("conflict")
	ErrLessonDebtLimit                 = errors.New("lesson_debt_limit")
	ErrInvalidState                    = errors.New("invalid_state")
	ErrAttachmentQuota                 = fmt.Errorf("attachment_quota_exceeded: %w", ErrInvalidState)
	ErrAttachmentValidationUnavailable = errors.New("attachment_validation_unavailable")
	ErrInternal                        = errors.New("internal_error")
)
