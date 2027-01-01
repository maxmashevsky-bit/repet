package application

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type messagesPageReader interface {
	ReadMessagesPage(context.Context, domain.User, domain.MessagesPageQuery) (domain.MessagesPageData, error)
}

type messagesPanelReader interface {
	ChatContext(context.Context, domain.User, string, int64) (domain.ChatContext, error)
}

type MessagesPage struct {
	messages messagesPageReader
	panel    messagesPanelReader
}

type MessagesPageView struct {
	domain.MessagesPageData
	Context            *domain.ChatContext `json:"context,omitempty"`
	ContextUnavailable bool                `json:"context_unavailable,omitempty"`
}

func NewMessagesPage(messages messagesPageReader, panel messagesPanelReader) MessagesPage {
	return MessagesPage{messages: messages, panel: panel}
}

func (p MessagesPage) Read(ctx context.Context, actor domain.User, query domain.MessagesPageQuery) (MessagesPageView, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	query.Search = strings.TrimSpace(query.Search)
	if utf8.RuneCountInString(query.Search) > 120 ||
		(query.Kind != "" && query.Kind != "student" && query.Kind != "guardian") ||
		(query.ConversationID != "" && !platform.ValidUUID(query.ConversationID)) ||
		(query.After != nil && (!platform.ValidUUID(query.After.ID) || query.After.Activity.IsZero())) {
		return MessagesPageView{}, apperr.ErrBadRequest
	}
	data, err := p.messages.ReadMessagesPage(ctx, actor, query)
	if err != nil {
		return MessagesPageView{}, err
	}
	view := MessagesPageView{MessagesPageData: data}
	if view.Selected == nil || !query.IncludeHistory {
		return view, nil
	}
	panelContext, stopPanel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer stopPanel()
	panel, err := p.panel.ChatContext(panelContext, actor, view.Selected.ID, 0)
	switch {
	case err == nil:
		view.Context = &panel
	case errors.Is(err, apperr.ErrNotFound):
		// Revocation between the two reads. Return no previews from the earlier snapshot.
		view = MessagesPageView{MessagesPageData: domain.MessagesPageData{Conversations: []domain.Conversation{}}}
	case ctx.Err() != nil:
		return MessagesPageView{}, ctx.Err()
	default:
		view.ContextUnavailable = true
	}
	return view, nil
}
