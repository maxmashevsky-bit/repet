package application

import (
	"context"
	"errors"
	"testing"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

type stubMessagesPage struct {
	result domain.MessagesPageData
}

func (stub stubMessagesPage) ReadMessagesPage(context.Context, domain.User, domain.MessagesPageQuery) (domain.MessagesPageData, error) {
	return stub.result, nil
}

type stubMessagesPanel struct{ err error }

func (stub stubMessagesPanel) ChatContext(context.Context, domain.User, string, int64) (domain.ChatContext, error) {
	return domain.ChatContext{}, stub.err
}

func TestMessagesPagePanelFailure(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000075"
	selected := domain.Conversation{ID: id}
	repository := stubMessagesPage{result: domain.MessagesPageData{
		Selected: &selected, Conversations: []domain.Conversation{selected}, Thread: &domain.ConversationMessages{},
	}}
	query := domain.MessagesPageQuery{ConversationID: id, IncludeHistory: true}
	actor := domain.User{}

	unavailable := NewMessagesPage(repository, stubMessagesPanel{err: errors.New("calendar unavailable")})
	view, err := unavailable.Read(t.Context(), actor, query)
	if err != nil || !view.ContextUnavailable || view.Selected == nil || view.Thread == nil || view.Context != nil {
		t.Fatalf("panel failure affects the readable thread: %+v %v", view, err)
	}

	revoked := NewMessagesPage(repository, stubMessagesPanel{err: apperr.ErrNotFound})
	view, err = revoked.Read(t.Context(), actor, query)
	if err != nil || view.Selected != nil || view.Thread != nil || len(view.Conversations) != 0 {
		t.Fatalf("earlier snapshot survived access revocation: %+v %v", view, err)
	}
}
