package config

import (
	"errors"
	"net"
	"strconv"
)

func (c Config) BotInternalEnabled() bool {
	return c.TelegramBridgeSecret != "" || c.LearningTelegram.Enabled() || c.LearningVK.Enabled()
}

func (c Config) ValidateBotInternal() error {
	if !c.BotInternalEnabled() && c.BotInternalAddr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(c.BotInternalAddr)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 {
		return errors.New("BOT_INTERNAL_ADDR must be a private listener address with a port when a bot is configured")
	}
	for _, publicAddr := range []string{c.HTTPAddr, c.HTMLPreviewAddr} {
		_, publicPort, err := net.SplitHostPort(publicAddr)
		publicNumber, _ := strconv.ParseUint(publicPort, 10, 16)
		if err == nil && number == publicNumber {
			return errors.New("BOT_INTERNAL_ADDR must use a separate port from the public listeners")
		}
	}
	if c.LearningVK.BotToken != "" && (c.LearningVK.BotToken == c.TelegramBridgeSecret || c.LearningVK.BotToken == c.LearningTelegram.LinkSecret) {
		return errors.New("VK bot token and private bot service keys must be separate")
	}
	return nil
}
