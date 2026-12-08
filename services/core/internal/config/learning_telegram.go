package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type LearningTelegramConfig struct {
	Username       string
	BotToken       string
	LinkSecret     string
	BotAPIURL      string
	UseBridge      bool
	AssignmentLead time.Duration
	LessonLead     time.Duration
}

const telegramAPIOrigin = "https://api.telegram.org"

var learningBotUsername = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{1,28}[Bb][Oo][Tt]$`)

func (c LearningTelegramConfig) Enabled() bool { return c.Username != "" }

// LoadLearningTelegram also runs in the polling process, which does not
// require credentials for the site's database or mail server.
func LoadLearningTelegram(appEnv string) (LearningTelegramConfig, error) {
	cfg := LearningTelegramConfig{
		Username:  strings.TrimSpace(os.Getenv("LEARNING_TELEGRAM_BOT_USERNAME")),
		BotAPIURL: strings.TrimSpace(os.Getenv("LEARNING_TELEGRAM_BOT_API_URL")),
	}
	var err error
	switch strings.TrimSpace(os.Getenv("LEARNING_TELEGRAM_USE_BRIDGE")) {
	case "true":
		cfg.UseBridge = true
	case "", "false":
	default:
		return cfg, errors.New("LEARNING_TELEGRAM_USE_BRIDGE must be true or false")
	}
	cfg.BotToken, err = readLearningTelegramCredential("LEARNING_TELEGRAM_BOT_TOKEN_FILE")
	if err != nil {
		return cfg, err
	}
	cfg.LinkSecret, err = readLearningTelegramCredential("LEARNING_TELEGRAM_LINK_SECRET_FILE")
	if err != nil {
		return cfg, err
	}
	cfg.AssignmentLead, err = learningTelegramLead("LEARNING_TELEGRAM_HOMEWORK_LEAD", 24*time.Hour)
	if err != nil {
		return cfg, err
	}
	cfg.LessonLead, err = learningTelegramLead("LEARNING_TELEGRAM_LESSON_LEAD", 30*time.Minute)
	if err != nil {
		return cfg, err
	}
	return cfg, cfg.validate(appEnv)
}

func (c LearningTelegramConfig) validate(appEnv string) error {
	if !c.Enabled() && c.BotToken == "" && c.LinkSecret == "" && c.BotAPIURL == "" && !c.UseBridge {
		return nil
	}
	if !learningBotUsername.MatchString(c.Username) || len(c.BotToken) > 128 || !telegramBotToken.MatchString(c.BotToken) ||
		!telegramPairingCode.MatchString(c.LinkSecret) {
		return errors.New("learning Telegram requires a BotFather username, bot token file and dedicated 32–64 character URL-safe link secret file")
	}
	if c.BotAPIURL == "" {
		return nil
	}
	origin, err := parseOrigin(c.BotAPIURL)
	if err != nil || (appEnv == "production" && strings.TrimSuffix(c.BotAPIURL, "/") != telegramAPIOrigin) ||
		(origin.Scheme != "https" && !isLoopbackHTTP(origin)) {
		return errors.New("invalid LEARNING_TELEGRAM_BOT_API_URL")
	}
	return nil
}

func parseOrigin(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return nil, errors.New("invalid origin")
	}
	return u, nil
}

func isHTTPSOrigin(value string) bool {
	u, err := parseOrigin(value)
	return err == nil && u.Scheme == "https"
}

func isLoopbackHTTP(u *url.URL) bool {
	return u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback())
}

func learningTelegramLead(name string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	lead, err := time.ParseDuration(value)
	if err != nil || lead < time.Second || lead > 168*time.Hour {
		return 0, fmt.Errorf("%s must be a duration between 1s and 168h", name)
	}
	return lead, nil
}

func readLearningTelegramCredential(name string) (string, error) {
	path := strings.TrimSpace(os.Getenv(name))
	if path == "" {
		return "", nil
	}
	f, err := os.Open(path) // #nosec G304 G703 -- The operator configures the file path in the process environment.
	if err != nil {
		return "", fmt.Errorf("could not open %s", name)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 257))
	value := strings.TrimSpace(string(data))
	if err != nil || len(data) > 256 || value == "" {
		return "", fmt.Errorf("could not read %s", name)
	}
	return value, nil
}
