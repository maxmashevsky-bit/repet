package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
	"tutor-platform/services/core/internal/vk"
)

type notificationMode string

const (
	notificationEmbedded notificationMode = "embedded"
	notificationExternal notificationMode = "external"
	notificationWorker   notificationMode = "worker"
)

func parseNotificationMode(value string) (notificationMode, error) {
	switch notificationMode(value) {
	case "", notificationEmbedded:
		return notificationEmbedded, nil
	case notificationExternal, notificationWorker:
		return notificationMode(value), nil
	default:
		return "", fmt.Errorf("unknown notification mode")
	}
}

func runNotifications(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger) {
	var telegramSender store.LearningTelegramSender
	if cfg.LearningTelegram.Enabled() {
		telegramSender = telegram.NewLearningBotClient(cfg.LearningTelegram.BotToken, cfg.LearningTelegram.BotAPIURL, nil)
	}
	var vkSender store.LearningVKSender
	if cfg.LearningVK.Enabled() {
		vkSender = vk.NewLearningBotClient(cfg.LearningVK.GroupID, cfg.LearningVK.BotToken, cfg.LearningVK.BotAPIURL, nil)
	}
	remindersDone := make(chan struct{})
	go func() {
		defer close(remindersDone)
		st.RunLessonReminders(ctx, log)
	}()
	st.RunLearningNotifications(ctx, log, telegramSender, vkSender, strings.TrimRight(cfg.AppPublicURL, "/"),
		cfg.LearningTelegram.AssignmentLead, cfg.LearningTelegram.LessonLead)
	<-remindersDone
}
