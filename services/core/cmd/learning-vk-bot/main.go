package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/vk"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	bot, err := loadLearningBot()
	if err != nil {
		log.Error("could not configure learning VK bot", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bot.Run(ctx, log)
}

func loadLearningBot() (*vk.LearningBot, error) {
	appEnv := os.Getenv("APP_ENV")
	cfg, err := config.LoadLearningVK(appEnv)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled() {
		return nil, errors.New("LEARNING_VK_GROUP_ID and credential files are required")
	}
	publicURL := strings.TrimSpace(os.Getenv("APP_PUBLIC_URL"))
	if publicURL == "" {
		publicURL = strings.TrimSpace(os.Getenv("REPET_SITE_URL"))
	}
	transport, err := learningSiteTransport()
	if err != nil {
		return nil, err
	}
	client := vk.NewLearningBotClient(cfg.GroupID, cfg.BotToken, cfg.BotAPIURL, nil)
	return vk.NewLearningBot(strings.TrimSpace(os.Getenv("BOT_INTERNAL_URL")), publicURL, cfg.LinkSecret, client, transport)
}

func learningSiteTransport() (http.RoundTripper, error) {
	path := strings.TrimSpace(os.Getenv("LEARNING_VK_SITE_CA_FILE"))
	if path == "" {
		return nil, nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errors.New("could not read system certificate pool")
	}
	data, err := os.ReadFile(path) // #nosec G304 G703 -- The operator supplies the CA bundle path in the process environment.
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("could not read LEARNING_VK_SITE_CA_FILE")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}
