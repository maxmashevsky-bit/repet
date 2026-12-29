package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequiredMFAKeyFileConfiguration(t *testing.T) {
	t.Setenv("REQUIRE_PRIVILEGED_MFA", "true")
	t.Setenv("AUTH_MFA_KEY", "")
	t.Setenv("AUTH_MFA_KEY_FILE", "")
	t.Setenv("AUTH_MAIL_KEY", "")
	t.Setenv("AUTH_MAIL_KEY_FILE", "")

	var cfg Config
	if err := loadAuthMFA(&cfg); err == nil || !strings.Contains(err.Error(), "requires AUTH_MFA_KEY") {
		t.Fatalf("mandatory MFA without a key: %v", err)
	}

	value := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	path := filepath.Join(t.TempDir(), "synthetic-mfa-key")
	if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_MFA_KEY_FILE", path)
	t.Setenv("AUTH_MFA_KEY", value)
	if err := loadAuthMFA(&cfg); err == nil || !strings.Contains(err.Error(), "set only AUTH_MFA_KEY") {
		t.Fatalf("two key sources were not rejected: %v", err)
	}

	t.Setenv("AUTH_MFA_KEY", "")
	if err := loadAuthMFA(&cfg); err != nil || !cfg.RequirePrivilegedMFA || len(cfg.AuthMFAKey) != 32 {
		t.Fatalf("mandatory MFA with a valid key file: %v", err)
	}
}
