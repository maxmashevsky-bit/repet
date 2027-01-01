package application

import (
	"context"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type messageRepository interface {
	SendChatMessage(context.Context, domain.User, string, domain.MessageInput, string) (domain.Message, error)
}

type Messaging struct {
	repository messageRepository
}

func NewMessaging(repository messageRepository) Messaging {
	return Messaging{repository: repository}
}

func (m Messaging) Send(ctx context.Context, actor domain.User, conversationID string, input domain.MessageInput, key string) (domain.Message, error) {
	if key == "" {
		var err error
		key, err = platform.NewUUID()
		if err != nil {
			return domain.Message{}, err
		}
	}
	return m.repository.SendChatMessage(ctx, actor, conversationID, input, key)
}
