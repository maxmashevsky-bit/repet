package identity

import (
	"context"

	"tutor-platform/services/core/internal/domain"
)

type StudentInvitationRepository interface {
	CreateInvitation(context.Context, domain.User, string, string) (domain.Invitation, string, error)
	CreateReplayableInvitation(context.Context, domain.User, string, string, string, string) (domain.Invitation, string, error)
}

type StudentInvitation struct {
	repository StudentInvitationRepository
}

func NewStudentInvitation(repository StudentInvitationRepository) StudentInvitation {
	return StudentInvitation{repository: repository}
}

func (op StudentInvitation) Run(ctx context.Context, actor domain.User, email, name, requestID, retryToken string) (domain.Invitation, string, error) {
	if requestID == "" {
		return op.repository.CreateInvitation(ctx, actor, email, name)
	}
	return op.repository.CreateReplayableInvitation(ctx, actor, email, name, requestID, retryToken)
}
