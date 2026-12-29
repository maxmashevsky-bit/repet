package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
	"tutor-platform/services/core/internal/telegram"
)

func runApplicationTelegram(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger) {
	owner := cfg.TutorApplicationOwnerEmail
	chatID := cfg.TutorApplicationTelegramChatID
	poller := telegram.NewPairingPoller(cfg.TutorApplicationTelegramToken, nil)
	actions := cfg.TelegramApplicationActions && cfg.TelegramApplicationAccess.AllowsChanges()
	var sender *telegram.ApplicationSender
	timer := time.NewTimer(0)
	defer timer.Stop()
	var wake <-chan struct{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-wake:
			timer.Stop()
		}
		wake = nil
		if sender == nil {
			if chatID == 0 {
				var err error
				chatID, err = resolveApplicationChat(ctx, st, poller, owner, cfg.TutorApplicationTelegramPairingCode)
				if err != nil && ctx.Err() == nil {
					log.Warn("could not check tutor application Telegram connection")
				}
				if chatID == 0 {
					timer.Reset(5 * time.Second)
					continue
				}
				log.Info("tutor application Telegram chat connected")
			}
			if cfg.LearningTelegram.UseBridge {
				client := telegram.NewLearningBotClient(cfg.LearningTelegram.BotToken, cfg.LearningTelegram.BotAPIURL, nil)
				sender = client.ApplicationSender(chatID, cfg.AppPublicURL, actions)
			} else {
				sender = telegram.NewApplicationSender(cfg.TutorApplicationTelegramToken, chatID, cfg.AppPublicURL, actions, nil)
			}
		}
		if cfg.LearningTelegram.UseBridge {
			actor, err := st.TelegramLinkedTutor(ctx, chatID)
			if err != nil || actor.OrganizationID != store.DefaultOrganizationID || !strings.EqualFold(actor.Email, owner) {
				if err != nil && !errors.Is(err, apperr.ErrForbidden) && ctx.Err() == nil {
					log.Warn("could not verify the linked Telegram account for tutor applications")
				}
				timer.Reset(30 * time.Second)
				continue
			}
		}
		worked, err := st.ProcessTutorApplicationTelegram(ctx, owner, chatID, sender.Send)
		if err != nil && ctx.Err() == nil {
			log.Warn("tutor application Telegram notification attempt failed")
		}
		if worked {
			timer.Reset(2 * time.Second)
		} else {
			wake = st.TutorApplicationWake()
			// The fallback also picks up persisted retries and work from other replicas.
			timer.Reset(30 * time.Second)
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
