package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLearningVK(t *testing.T) {
	t.Setenv("LEARNING_VK_GROUP_ID", "")
	t.Setenv("LEARNING_VK_BOT_TOKEN_FILE", "")
	t.Setenv("LEARNING_VK_LINK_SECRET_FILE", "")
	t.Setenv("LEARNING_VK_BOT_API_URL", "")
	if cfg, err := LoadLearningVK("production"); err != nil || cfg.Enabled() {
		t.Fatal("VK must remain optional")
	}

	t.Setenv("LEARNING_VK_GROUP_ID", "-123")
	if _, err := LoadLearningVK("production"); err == nil {
		t.Fatal("negative community ID was accepted")
	}
	t.Setenv("LEARNING_VK_GROUP_ID", "123")
	if _, err := LoadLearningVK("production"); err == nil {
		t.Fatal("configuration without credentials was accepted")
	}

	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	secretFile := filepath.Join(dir, "link")
	const token = "example-vk-community-token"
	secret := strings.Repeat("l", 43)
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEARNING_VK_BOT_TOKEN_FILE", tokenFile)
	t.Setenv("LEARNING_VK_LINK_SECRET_FILE", secretFile)
	cfg, err := LoadLearningVK("production")
	if err != nil || cfg.GroupID != 123 || cfg.BotToken != token || cfg.LinkSecret != secret {
		t.Fatal("community credentials were not loaded")
	}

	t.Setenv("LEARNING_VK_BOT_API_URL", "http://127.0.0.1:1234")
	if _, err := LoadLearningVK("production"); err == nil {
		t.Fatal("production accepted a local override")
	}
	if _, err := LoadLearningVK("development"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEARNING_VK_BOT_API_URL", "https://example.com")
	if _, err := LoadLearningVK("development"); err == nil {
		t.Fatal("development accepted a nonlocal override")
	}
}
