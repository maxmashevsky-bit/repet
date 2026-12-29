package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/telegram"
)

func main() {
	check := flag.Bool("check-learning", false, "check the learning bot identity and webhook status without polling Telegram updates")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	bot, err := loadBot()
	if err != nil {
		log.Error("could not configure Telegram bot", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *check {
		if err := bot.CheckLearningConnection(ctx); err != nil {
			log.Error("learning Telegram bot check failed", "error", err)
			os.Exit(1)
		}
		log.Info("learning Telegram bot identity and webhook status verified")
		return
	}
	bot.Run(ctx, log)
}

func loadBot() (*telegram.Bot, error) {
	chatID, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("TELEGRAM_BRIDGE_CHAT_ID")), 10, 64)
	if err != nil || chatID <= 0 {
		return nil, fmt.Errorf("TELEGRAM_BRIDGE_CHAT_ID must be a positive private chat ID")
	}
	secret, err := readCredential("TELEGRAM_BRIDGE_SECRET_FILE")
	if err != nil {
		return nil, err
	}
	token, err := readCredential("TUTOR_APPLICATION_TELEGRAM_TOKEN_FILE")
	if err != nil {
		return nil, err
	}
	publicURL := strings.TrimSpace(os.Getenv("APP_PUBLIC_URL"))
	if publicURL == "" {
		publicURL = strings.TrimSpace(os.Getenv("REPET_SITE_URL"))
	}
	bot, err := telegram.NewBot(strings.TrimSpace(os.Getenv("BOT_INTERNAL_URL")), publicURL, secret, token, chatID, nil)
	if err != nil {
		return nil, err
	}
	access, err := config.LoadTelegramApplicationAccess()
	if err != nil {
		return nil, err
	}
	bot.SetApplicationAccess(access)
	learning, err := config.LoadLearningTelegram(os.Getenv("APP_ENV"))
	if err != nil || !learning.UseBridge {
		return bot, err
	}
	if learning.BotToken != token {
		return nil, fmt.Errorf("learning notifications and the Telegram bridge must use the same bot token")
	}
	return bot, bot.EnableLearningNotifications(learning.Username, learning.LinkSecret, learning.BotAPIURL)
}

func readCredential(variable string) (string, error) {
	path := strings.TrimSpace(os.Getenv(variable))
	if path == "" {
		return "", fmt.Errorf("%s must point to the credential file", variable)
	}
	file, err := os.Open(path) // #nosec G304 G703 -- Only the operator's process environment supplies the credential file path.
	if err != nil {
		return "", fmt.Errorf("could not open credential from %s", variable)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 257))
	if err != nil || len(data) > 256 {
		return "", fmt.Errorf("could not read credential from %s", variable)
	}
	return strings.TrimSpace(string(data)), nil
}
