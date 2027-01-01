package application

import (
	"context"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

// Visibility belongs to the repository query, including read receipts.
// Never authorize a write from an earlier list of visible notifications.
type notificationRepository interface {
	ListNotificationsPage(context.Context, domain.User, int) ([]domain.Notification, error)
	NotificationSummary(context.Context, domain.User) (domain.NotificationSummary, error)
	MarkNotificationRead(context.Context, domain.User, string) error
	MarkAllNotificationsRead(context.Context, domain.User) error
}

type Notifications struct{ repository notificationRepository }

func NewNotifications(repository notificationRepository) Notifications {
	return Notifications{repository: repository}
}

func (n Notifications) List(ctx context.Context, actor domain.User, offset int) ([]domain.Notification, error) {
	if offset < 0 || offset > 100000 {
		return nil, apperr.ErrBadRequest
	}
	return n.repository.ListNotificationsPage(ctx, actor, offset)
}

func (n Notifications) Summary(ctx context.Context, actor domain.User) (domain.NotificationSummary, error) {
	return n.repository.NotificationSummary(ctx, actor)
}

func (n Notifications) MarkRead(ctx context.Context, actor domain.User, id string) error {
	if !platform.ValidUUID(id) {
		return apperr.ErrBadRequest
	}
	return n.repository.MarkNotificationRead(ctx, actor, id)
}

func (n Notifications) MarkAllRead(ctx context.Context, actor domain.User) error {
	return n.repository.MarkAllNotificationsRead(ctx, actor)
}
