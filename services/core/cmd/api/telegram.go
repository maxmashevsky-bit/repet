package main

import (
	"context"
	"log/slog"
	"time"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
)

func runApplicationTelegram(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger) {
	owner := cfg.TutorApplicationOwnerEmail
	chatID := cfg.TutorApplicationTelegramChatID
	poller := telegram.NewPairingPoller(cfg.TutorApplicationTelegramToken, nil)
	var sender *telegram.ApplicationSender
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if sender == nil {
				if chatID == 0 {
					var err error
					chatID, err = resolveApplicationChat(ctx, st, poller, owner, cfg.TutorApplicationTelegramPairingCode)
					if err != nil && ctx.Err() == nil {
						log.Warn("could not check tutor application Telegram connection")
					}
					if chatID == 0 {
						continue
					}
					log.Info("tutor application Telegram chat connected")
				}
				sender = telegram.NewApplicationSender(cfg.TutorApplicationTelegramToken, chatID, nil)
			}
			if _, err := st.ProcessTutorApplicationTelegram(ctx, owner, chatID, sender.Send); err != nil && ctx.Err() == nil {
				log.Warn("tutor application Telegram notification attempt failed")
			}
		}
	}
}

func resolveApplicationChat(ctx context.Context, st *store.Store, poller *telegram.PairingPoller, owner, code string) (int64, error) {
	chatID, err := st.TutorApplicationTelegramChat(ctx, owner)
	if err != nil || chatID != 0 {
		return chatID, err
	}
	chatID, err = poller.Poll(ctx, code)
	if err != nil || chatID == 0 {
		return chatID, err
	}
	if err := st.ConnectTutorApplicationTelegramChat(ctx, owner, chatID); err != nil {
		return 0, err
	}
	return st.TutorApplicationTelegramChat(ctx, owner)
}
