package config

import (
	"errors"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type LearningVKConfig struct {
	GroupID    int64
	BotToken   string
	LinkSecret string
	BotAPIURL  string
}

var learningVKToken = regexp.MustCompile(`^[A-Za-z0-9._-]{1,256}$`)

func (c LearningVKConfig) Enabled() bool { return c.GroupID > 0 }

// LoadLearningVK also runs in the community bot, which needs no database.
func LoadLearningVK(appEnv string) (LearningVKConfig, error) {
	cfg := LearningVKConfig{BotAPIURL: strings.TrimSpace(os.Getenv("LEARNING_VK_BOT_API_URL"))}
	var err error
	if id := strings.TrimSpace(os.Getenv("LEARNING_VK_GROUP_ID")); id != "" {
		cfg.GroupID, err = strconv.ParseInt(id, 10, 64)
		if err != nil || !cfg.Enabled() {
			return cfg, errors.New("LEARNING_VK_GROUP_ID must be a positive community ID")
		}
	}
	cfg.BotToken, err = readLearningTelegramCredential("LEARNING_VK_BOT_TOKEN_FILE")
	if err != nil {
		return cfg, err
	}
	cfg.LinkSecret, err = readLearningTelegramCredential("LEARNING_VK_LINK_SECRET_FILE")
	if err != nil {
		return cfg, err
	}
	return cfg, cfg.validate(appEnv)
}

func (c LearningVKConfig) validate(appEnv string) error {
	if c.GroupID == 0 && c.BotToken == "" && c.LinkSecret == "" && c.BotAPIURL == "" {
		return nil
	}
	if !c.Enabled() || !learningVKToken.MatchString(c.BotToken) ||
		!telegramPairingCode.MatchString(c.LinkSecret) || c.BotToken == c.LinkSecret {
		return errors.New("learning VK requires a community ID, token file and a dedicated 32–64 character URL-safe link secret file")
	}
	if c.BotAPIURL == "" {
		return nil
	}
	origin, err := parseOrigin(c.BotAPIURL)
	if appEnv == "production" || err != nil || (origin.Scheme != "http" && origin.Scheme != "https") ||
		(!strings.EqualFold(origin.Hostname(), "localhost") && !net.ParseIP(origin.Hostname()).IsLoopback()) {
		return errors.New("LEARNING_VK_BOT_API_URL is only available for a local VK emulator in development")
	}
	return nil
}
