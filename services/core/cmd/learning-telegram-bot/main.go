package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/telegram"
)

func main() {
	check := flag.Bool("check", false, "check the bot identity and webhook status without polling Telegram updates")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	bot, err := loadLearningBot()
	if err != nil {
		log.Error("could not configure learning Telegram bot", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *check {
		if err := bot.CheckConnection(ctx); err != nil {
			log.Error("learning Telegram bot check failed", "error", err)
			os.Exit(1)
		}
		log.Info("learning Telegram bot identity and webhook status verified")
		return
	}
	bot.Run(ctx, log)
}

func loadLearningBot() (*telegram.LearningBot, error) {
	appEnv := os.Getenv("APP_ENV")
	cfg, err := config.LoadLearningTelegram(appEnv)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled() {
		return nil, errors.New("LEARNING_TELEGRAM_BOT_USERNAME and credential files are required")
	}
	if cfg.UseBridge {
		return nil, errors.New("learning Telegram bridge mode runs in telegram-bot")
	}
	publicURL := strings.TrimSpace(os.Getenv("APP_PUBLIC_URL"))
	if publicURL == "" {
		publicURL = strings.TrimSpace(os.Getenv("REPET_SITE_URL"))
	}
	transport, err := learningSiteTransport()
	if err != nil {
		return nil, err
	}
	client := telegram.NewLearningBotClient(cfg.BotToken, cfg.BotAPIURL, nil)
	return telegram.NewLearningBot(strings.TrimSpace(os.Getenv("BOT_INTERNAL_URL")), publicURL, cfg.Username, cfg.LinkSecret, client, transport)
}

func learningSiteTransport() (http.RoundTripper, error) {
	path := strings.TrimSpace(os.Getenv("LEARNING_TELEGRAM_SITE_CA_FILE"))
	if path == "" {
		return nil, nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errors.New("could not read system certificate pool")
	}
	data, err := os.ReadFile(path) // #nosec G304 G703 -- The operator configures the CA file path in the process environment.
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("could not read LEARNING_TELEGRAM_SITE_CA_FILE")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}
