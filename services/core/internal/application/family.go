package application

import (
	"context"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type familyRevoker interface {
	RevokeGuardianLink(context.Context, domain.User, string) error
}

type Family struct{ repository familyRevoker }

func NewFamily(repository familyRevoker) Family { return Family{repository: repository} }

// Revoke takes the session actor. Membership, pending tutor requests, repeat
// requests and the audit record must be decided in one database transaction.
func (f Family) Revoke(ctx context.Context, actor domain.User, linkID string) error {
	if !platform.ValidUUID(linkID) {
		return apperr.ErrBadRequest
	}
	return f.repository.RevokeGuardianLink(ctx, actor, linkID)
}
