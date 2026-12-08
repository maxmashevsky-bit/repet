package config

import (
	"os"
	"testing"
)

func TestEmailVerificationDefaultAndExplicitDevelopmentOptOut(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("APP_PUBLIC_URL", "http://127.0.0.1:3000")
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://127.0.0.1:3000")
	t.Setenv("SMTP_ADDR", "127.0.0.1:1025")
	t.Setenv("SMTP_FROM", "no-reply@example.test")
	t.Setenv("DATABASE_URL_FILE", "")
	t.Setenv("SMTP_PASSWORD_FILE", "")
	t.Setenv("HTML_PREVIEW_PUBLIC_URL", "http://html.localhost:8081")
	t.Setenv("REQUIRE_EMAIL_VERIFICATION", "true")
	if err := os.Unsetenv("REQUIRE_EMAIL_VERIFICATION"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil || !cfg.RequireEmailVerification {
		t.Fatalf("verification must default on: required=%t error=%v", cfg.RequireEmailVerification, err)
	}
	if !cfg.AuthRateLimitsEnabled {
		t.Fatal("Load must enable authentication rate limits")
	}
	t.Setenv("REQUIRE_EMAIL_VERIFICATION", "false")
	cfg, err = Load()
	if err != nil || cfg.RequireEmailVerification {
		t.Fatal("explicit development opt-out failed", err)
	}
	for _, value := range []string{"", "flase", "TRUE", "0"} {
		t.Setenv("REQUIRE_EMAIL_VERIFICATION", value)
		if _, err := Load(); err == nil {
			t.Fatal("invalid verification setting accepted", value)
		}
	}
}

func TestProductionEmailConfig(t *testing.T) {
	cfg := Config{AppEnv: "production", DatabaseURL: "postgres://example", CookieSecure: true, CORSAllowedOrigins: []string{"https://example.test"}, AppPublicURL: "https://example.test", HTMLPreviewPublicURL: "https://lessons.example.net", RequireEmailVerification: true, AuthRateLimitsEnabled: true, SMTPAddr: "smtp.example.test:587", SMTPFrom: "no-reply@example.test", SMTPUser: "fixture", SMTPPassword: "fixture"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []Config{
		func() Config { copy := cfg; copy.SMTPUser = " "; return copy }(),
		func() Config { copy := cfg; copy.SMTPPassword = " "; return copy }(),
	} {
		if missing.Validate() == nil {
			t.Fatal("production allowed incomplete SMTP credentials")
		}
	}
	cfg.AuthRateLimitsEnabled = false
	if cfg.Validate() == nil {
		t.Fatal("production allowed rate limit bypass")
	}
	cfg.AuthRateLimitsEnabled = true
	cfg.RequireEmailVerification = false
	if cfg.Validate() == nil {
		t.Fatal("production allowed verification bypass")
	}
	cfg.RequireEmailVerification = true
	for _, value := range []string{"http://example.test", "https://evil.test", "https://example.test/path"} {
		cfg.AppPublicURL = value
		if cfg.Validate() == nil {
			t.Fatal("invalid public URL accepted", value)
		}
	}
	cfg.AppPublicURL = "https://example.test"
	cfg.SMTPFrom = "a@example.test\r\nBcc: b@example.test"
	if cfg.Validate() == nil {
		t.Fatal("sender header injection accepted")
	}
}

func TestHTMLPreviewIsolationConfig(t *testing.T) {
	cfg := Config{AppEnv: "development", DatabaseURL: "postgres://example", CORSAllowedOrigins: []string{"http://localhost:3000"}, HTMLPreviewPublicURL: "http://html.localhost:8081"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"http://localhost:8081", "javascript:alert(1)", "https://user:pass@html.example.test", "https://html.example.test/path", "https://html.example.test?token=x"} {
		cfg.HTMLPreviewPublicURL = value
		if cfg.Validate() == nil {
			t.Fatal("accepted", value)
		}
	}
}

func TestProductionRejectsDevAuth(t *testing.T) {
	cfg := Config{
		AppEnv:               "production",
		DatabaseURL:          "postgres://example",
		CORSAllowedOrigins:   []string{"https://example.test"},
		DevAuthEnabled:       true,
		RequestBodyLimitByte: 1,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected production config with dev auth to fail")
	}
}

func TestProductionRequiresSecureCookie(t *testing.T) {
	cfg := Config{
		AppEnv:               "production",
		DatabaseURL:          "postgres://example",
		CORSAllowedOrigins:   []string{"https://example.test"},
		RequestBodyLimitByte: 1,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected production config with insecure cookie to fail")
	}
}

func TestTrustedProxyConfig(t *testing.T) {
	cfg := Config{AppEnv: "development", DatabaseURL: "postgres://example", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	for _, value := range []string{"172.30.55.10/32", "2001:db8::10/128"} {
		cfg.TrustedProxyCIDRs = []string{value}
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []string{"0.0.0.0/0", "::/0", "172.30.55.10", "bad", "::ffff:172.30.55.10/128"} {
		cfg.TrustedProxyCIDRs = []string{value}
		if cfg.Validate() == nil {
			t.Fatal("unsafe proxy range accepted", value)
		}
	}
}

func TestTelegramBridgeConfig(t *testing.T) {
	t.Setenv("TUTOR_APPLICATION_OWNER_EMAIL", "tutor@example.test")
	t.Setenv("TELEGRAM_BRIDGE_CHAT_ID", "1234")
	t.Setenv("TELEGRAM_BRIDGE_SECRET", "")
	path := t.TempDir() + "/bot.secret"
	const secret = "fixture-dedicated-bot-backend-only-key"
	if err := os.WriteFile(path, []byte(secret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TELEGRAM_BRIDGE_SECRET_FILE", path)
	cfg, err := Load()
	if err != nil || cfg.TelegramBridgeSecret != secret || cfg.TelegramBridgeChatID != 1234 {
		t.Fatal("could not load optional Telegram backend configuration", err)
	}
	for _, chat := range []string{"", "-1", "0", "bad"} {
		t.Setenv("TELEGRAM_BRIDGE_CHAT_ID", chat)
		if _, err := Load(); err == nil {
			t.Fatalf("bridge accepted chat %q", chat)
		}
	}
	t.Setenv("TELEGRAM_BRIDGE_CHAT_ID", "1234")
	t.Setenv("TELEGRAM_BRIDGE_SECRET_FILE", "")
	for _, key := range []string{"", "short", "12345:exampleBotToken"} {
		t.Setenv("TELEGRAM_BRIDGE_SECRET", key)
		if _, err := Load(); err == nil {
			t.Fatal("bridge accepted missing or weak dedicated credential")
		}
	}
	t.Setenv("TELEGRAM_BRIDGE_SECRET", secret)
	t.Setenv("TUTOR_APPLICATION_OWNER_EMAIL", "")
	if _, err := Load(); err == nil {
		t.Fatal("bridge accepted missing account binding")
	}
}

func TestTelegramApplicationActionsRequireOnePrivateChatAndHTTPS(t *testing.T) {
	t.Setenv("TUTOR_APPLICATION_OWNER_EMAIL", "tutor@example.test")
	t.Setenv("TUTOR_APPLICATION_TELEGRAM_TOKEN", "12345:synthetic-token")
	t.Setenv("TUTOR_APPLICATION_TELEGRAM_CHAT_ID", "1234")
	t.Setenv("TELEGRAM_BRIDGE_CHAT_ID", "1234")
	t.Setenv("TELEGRAM_BRIDGE_SECRET", "fixture-dedicated-bot-backend-only-key")
	t.Setenv("TELEGRAM_APPLICATION_ACTIONS", "true")
	t.Setenv("APP_PUBLIC_URL", "https://app.example.test")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.test")
	cfg, err := Load()
	if err != nil || !cfg.TelegramApplicationActions {
		t.Fatalf("interactive notifications did not load: %v", err)
	}
	otherChat := cfg
	otherChat.TelegramBridgeChatID++
	if err := otherChat.Validate(); err == nil {
		t.Fatal("accepted different chats for Telegram commands and notifications")
	}
	shared := cfg
	shared.LearningTelegram = LearningTelegramConfig{
		Username: "Maxim_Math_bot", BotToken: cfg.TutorApplicationTelegramToken,
		LinkSecret: "synthetic-learning-link-secret-1234",
	}
	if shared.Validate() == nil {
		t.Fatal("accepted one token for two independent bot processes")
	}
	shared.LearningTelegram.UseBridge = true
	if err := shared.Validate(); err != nil {
		t.Fatalf("rejected learning notifications handled by the existing bridge: %v", err)
	}
	shared.LearningTelegram.BotToken = "12345:different_token_for_same_bot"
	if shared.Validate() == nil {
		t.Fatal("accepted different tokens in bridge mode")
	}
	shared.LearningTelegram.BotToken = cfg.TutorApplicationTelegramToken
	shared.LearningTelegram.LinkSecret = cfg.TelegramBridgeSecret
	if shared.Validate() == nil {
		t.Fatal("accepted the bridge secret as the learning link secret")
	}
	cfg.AppPublicURL = "http://app.example.test"
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted a non-HTTPS site URL in a Telegram button")
	}
}
