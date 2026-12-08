package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLearningTelegramConfiguration(t *testing.T) {
	t.Setenv("LEARNING_TELEGRAM_BOT_USERNAME", "")
	t.Setenv("LEARNING_TELEGRAM_BOT_TOKEN_FILE", "")
	t.Setenv("LEARNING_TELEGRAM_LINK_SECRET_FILE", "")
	t.Setenv("LEARNING_TELEGRAM_BOT_API_URL", "")
	t.Setenv("LEARNING_TELEGRAM_HOMEWORK_LEAD", "")
	t.Setenv("LEARNING_TELEGRAM_LESSON_LEAD", "")
	cfg, err := LoadLearningTelegram("development")
	if err != nil || cfg.Enabled() || cfg.AssignmentLead != 24*time.Hour || cfg.LessonLead != 30*time.Minute {
		t.Fatal("Telegram should be off by default with the specified reminder intervals")
	}
	t.Setenv("LEARNING_TELEGRAM_BOT_USERNAME", "LearningFixtureBot")
	if _, err := LoadLearningTelegram("development"); err == nil {
		t.Fatal("Telegram enabled with missing file credentials")
	}
	dir := t.TempDir()
	botFile, secretFile := filepath.Join(dir, "bot"), filepath.Join(dir, "bridge")
	if err := os.WriteFile(botFile, []byte("445566:fixture_bot_token_for_test_only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte("fixture_link_secret_for_test_only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEARNING_TELEGRAM_BOT_TOKEN_FILE", botFile)
	t.Setenv("LEARNING_TELEGRAM_LINK_SECRET_FILE", secretFile)
	t.Setenv("LEARNING_TELEGRAM_HOMEWORK_LEAD", "48h")
	t.Setenv("LEARNING_TELEGRAM_LESSON_LEAD", "45m")
	t.Setenv("LEARNING_TELEGRAM_BOT_API_URL", "http://127.0.0.1:9999")
	cfg, err = LoadLearningTelegram("development")
	if err != nil || !cfg.Enabled() || cfg.AssignmentLead != 48*time.Hour || cfg.LessonLead != 45*time.Minute {
		t.Fatal("valid local Telegram configuration was rejected")
	}
	if _, err := LoadLearningTelegram("production"); err == nil {
		t.Fatal("production accepted a fixture Bot API URL")
	}
	t.Setenv("LEARNING_TELEGRAM_BOT_API_URL", "")
	if _, err := LoadLearningTelegram("production"); err != nil {
		t.Fatal("valid production Telegram credentials were rejected")
	}
	t.Setenv("APP_ENV", "development")
	t.Setenv("APP_PUBLIC_URL", "http://127.0.0.1:3000")
	if _, err := Load(); err == nil {
		t.Fatal("Telegram accepted a non-HTTPS canonical site")
	}
	t.Setenv("LEARNING_TELEGRAM_LESSON_LEAD", "500ms")
	if _, err := LoadLearningTelegram("development"); err == nil {
		t.Fatal("Telegram accepted an invalid reminder interval")
	}
}
