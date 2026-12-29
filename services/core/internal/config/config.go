package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"tutor-platform/services/core/internal/domain"
)

type Config struct {
	ObjectStoragePath                   string
	PDFExtractorURL                     string
	AppEnv                              string
	HTTPAddr                            string
	BotInternalAddr                     string
	HTMLPreviewAddr                     string
	HTMLPreviewPublicURL                string
	DatabaseURL                         string
	DatabasePassword                    string
	DatabaseMigrationsExternal          bool
	CORSAllowedOrigins                  []string
	DevAuthEnabled                      bool
	CookieSecure                        bool
	RequestBodyLimitByte                int64
	SMTPAddr                            string
	SMTPFrom                            string
	SMTPUser                            string
	SMTPPassword                        string
	TutorApplicationEmail               string
	TutorApplicationOwnerEmail          string
	TutorApplicationTelegramToken       string
	TutorApplicationTelegramChatID      int64
	TutorApplicationTelegramPairingCode string
	TelegramApplicationActions          bool
	TelegramApplicationAccess           domain.TelegramApplicationAccess
	TelegramBridgeSecret                string
	TelegramBridgeChatID                int64
	LearningTelegram                    LearningTelegramConfig
	LearningVK                          LearningVKConfig
	AppPublicURL                        string
	RequireEmailVerification            bool
	AuthRateLimitsEnabled               bool
	AuthMailKey                         []byte
	AuthMFAKey                          []byte
	RequirePrivilegedMFA                bool
	TrustedProxyCIDRs                   []string
	rateLimits                          map[RatePolicy]int
}

var telegramBotToken = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
var telegramPairingCode = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)

func LoadTelegramApplicationAccess() (domain.TelegramApplicationAccess, error) {
	mode := domain.TelegramApplicationAccess(getEnv("TELEGRAM_APPLICATION_ACCESS", "full"))
	switch mode {
	case domain.TelegramApplicationFull, domain.TelegramApplicationRead, domain.TelegramApplicationSignal:
		return mode, nil
	default:
		return "", errors.New("TELEGRAM_APPLICATION_ACCESS must be full, read or signal")
	}
}

func Load() (Config, error) {
	applicationAccess, err := LoadTelegramApplicationAccess()
	if err != nil {
		return Config{}, err
	}
	rateLimits, err := loadRateLimits()
	if err != nil {
		return Config{}, err
	}
	verification := getEnv("REQUIRE_EMAIL_VERIFICATION", "true")
	if verification != "true" && verification != "false" {
		return Config{}, errors.New("REQUIRE_EMAIL_VERIFICATION must be true or false")
	}
	migrationsExternal := getEnv("DATABASE_MIGRATIONS_EXTERNAL", "false")
	if migrationsExternal != "true" && migrationsExternal != "false" {
		return Config{}, errors.New("DATABASE_MIGRATIONS_EXTERNAL must be true or false")
	}
	telegramActions := getEnv("TELEGRAM_APPLICATION_ACTIONS", "false")
	if telegramActions != "true" && telegramActions != "false" {
		return Config{}, errors.New("TELEGRAM_APPLICATION_ACTIONS must be true or false")
	}
	var telegramChatID int64
	if value := strings.TrimSpace(getEnv("TUTOR_APPLICATION_TELEGRAM_CHAT_ID", "")); value != "" {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return Config{}, errors.New("TUTOR_APPLICATION_TELEGRAM_CHAT_ID must be a positive private chat ID")
		}
		telegramChatID = id
	}
	var bridgeChatID int64
	if raw := strings.TrimSpace(getEnv("TELEGRAM_BRIDGE_CHAT_ID", "")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return Config{}, errors.New("TELEGRAM_BRIDGE_CHAT_ID must be a positive private chat ID")
		}
		bridgeChatID = id
	}
	cfg := Config{
		ObjectStoragePath:                   getEnv("OBJECT_STORAGE_PATH", ".data/objects"),
		PDFExtractorURL:                     getEnv("PDF_EXTRACTOR_URL", ""),
		AppEnv:                              getEnv("APP_ENV", "development"),
		HTTPAddr:                            getEnv("HTTP_ADDR", ":8080"),
		BotInternalAddr:                     getEnv("BOT_INTERNAL_ADDR", "127.0.0.1:8082"),
		HTMLPreviewAddr:                     getEnv("HTML_PREVIEW_ADDR", ":8081"),
		HTMLPreviewPublicURL:                getEnv("HTML_PREVIEW_PUBLIC_URL", "http://html.localhost:8081"),
		DatabaseURL:                         getEnv("DATABASE_URL", "postgres://tutor:tutor@localhost:5432/tutor_platform?sslmode=disable"),
		DatabasePassword:                    os.Getenv("DATABASE_PASSWORD"),
		DatabaseMigrationsExternal:          migrationsExternal == "true",
		CORSAllowedOrigins:                  splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://127.0.0.1:3000")),
		DevAuthEnabled:                      getEnv("DEV_AUTH_ENABLED", "false") == "true",
		CookieSecure:                        getEnv("COOKIE_SECURE", "false") == "true",
		RequestBodyLimitByte:                parseInt64(getEnv("REQUEST_BODY_LIMIT_BYTES", "1048576"), 1048576),
		SMTPAddr:                            getEnv("SMTP_ADDR", "127.0.0.1:1025"),
		SMTPFrom:                            getEnv("SMTP_FROM", "no-reply@repet.local"),
		SMTPUser:                            getEnv("SMTP_USER", ""),
		SMTPPassword:                        getEnv("SMTP_PASSWORD", ""),
		TutorApplicationEmail:               strings.TrimSpace(getEnv("TUTOR_APPLICATION_EMAIL", "")),
		TutorApplicationOwnerEmail:          strings.ToLower(strings.TrimSpace(getEnv("TUTOR_APPLICATION_OWNER_EMAIL", ""))),
		TutorApplicationTelegramToken:       strings.TrimSpace(getEnv("TUTOR_APPLICATION_TELEGRAM_TOKEN", "")),
		TutorApplicationTelegramChatID:      telegramChatID,
		TutorApplicationTelegramPairingCode: strings.TrimSpace(getEnv("TUTOR_APPLICATION_TELEGRAM_PAIRING_CODE", "")),
		TelegramApplicationActions:          telegramActions == "true",
		TelegramApplicationAccess:           applicationAccess,
		TelegramBridgeChatID:                bridgeChatID,
		TelegramBridgeSecret:                strings.TrimSpace(getEnv("TELEGRAM_BRIDGE_SECRET", "")),
		AppPublicURL:                        getEnv("APP_PUBLIC_URL", "http://127.0.0.1:3000"),
		RequireEmailVerification:            verification == "true",
		AuthRateLimitsEnabled:               true,
		TrustedProxyCIDRs:                   splitCSV(getEnv("TRUSTED_PROXY_CIDRS", "")),
		rateLimits:                          rateLimits,
	}
	if _, configured := os.LookupEnv("TUTOR_APPLICATION_EMAIL"); !configured && cfg.AppEnv == "development" {
		cfg.TutorApplicationEmail = "tutor@repet.local"
	}
	for key, target := range map[string]*string{
		"DATABASE_URL":                            &cfg.DatabaseURL,
		"DATABASE_PASSWORD":                       &cfg.DatabasePassword,
		"TELEGRAM_BRIDGE_SECRET":                  &cfg.TelegramBridgeSecret,
		"SMTP_PASSWORD":                           &cfg.SMTPPassword,
		"TUTOR_APPLICATION_TELEGRAM_TOKEN":        &cfg.TutorApplicationTelegramToken,
		"TUTOR_APPLICATION_TELEGRAM_PAIRING_CODE": &cfg.TutorApplicationTelegramPairingCode,
	} {
		if path := getEnv(key+"_FILE", ""); path != "" {
			if os.Getenv(key) != "" {
				return Config{}, fmt.Errorf("set only %s or %s_FILE", key, key)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- The operator configures the secret-file path in the process environment.
			if err != nil {
				if strings.HasPrefix(key, "TUTOR_APPLICATION_TELEGRAM_") {
					return Config{}, fmt.Errorf("could not read %s_FILE", key)
				}
				return Config{}, fmt.Errorf("read %s_FILE: %w", key, err)
			}
			*target = strings.TrimSpace(string(data))
			if *target == "" {
				return Config{}, fmt.Errorf("%s_FILE is empty", key)
			}
		}
	}
	if err := loadAuthMFA(&cfg); err != nil {
		return Config{}, err
	}
	cfg.LearningTelegram, err = LoadLearningTelegram(cfg.AppEnv)
	if err != nil {
		return Config{}, err
	}
	cfg.LearningVK, err = LoadLearningVK(cfg.AppEnv)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if len(c.CORSAllowedOrigins) == 0 {
		return errors.New("at least one CORS origin is required")
	}
	for _, origin := range c.CORSAllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || origin != u.Scheme+"://"+u.Host ||
			(u.Scheme != "https" && (u.Scheme != "http" || c.AppEnv == "production")) {
			return errors.New("CORS_ALLOWED_ORIGINS must contain exact application origins")
		}
	}
	for _, value := range c.TrustedProxyCIDRs {
		prefix, err := netip.ParsePrefix(value)
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return errors.New("TRUSTED_PROXY_CIDRS requires explicit IPv4/IPv6 CIDRs, not a catch-all range")
		}
	}
	if c.HTMLPreviewPublicURL != "" {
		u, err := url.Parse(c.HTMLPreviewPublicURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || c.AppEnv == "production" && u.Scheme != "https" {
			return errors.New("invalid isolated HTML preview URL")
		}
		for _, origin := range c.CORSAllowedOrigins {
			app, err := url.Parse(origin)
			if err != nil || strings.EqualFold(app.Hostname(), u.Hostname()) {
				return errors.New("HTML preview requires a distinct hostname from every application origin")
			}
		}
	}
	if c.AppEnv == "" {
		return errors.New("APP_ENV is required")
	}
	if c.AppEnv == "production" && c.DevAuthEnabled {
		return errors.New("development auth cannot be enabled in production")
	}
	if c.AppEnv == "production" && !c.CookieSecure {
		return errors.New("COOKIE_SECURE must be enabled in production")
	}
	if c.AppEnv == "production" && !c.RequireEmailVerification {
		return errors.New("email verification is required in production")
	}
	if c.AppEnv == "production" && !c.AuthRateLimitsEnabled {
		return errors.New("authentication rate limits are required in production")
	}
	if c.AppEnv == "production" && (strings.TrimSpace(c.SMTPUser) == "" || strings.TrimSpace(c.SMTPPassword) == "") {
		return errors.New("SMTP_USER and SMTP_PASSWORD are required in production")
	}
	if c.TutorApplicationEmail != "" {
		address, err := mail.ParseAddress(c.TutorApplicationEmail)
		if err != nil || address.Address != c.TutorApplicationEmail || strings.ContainsAny(c.TutorApplicationEmail, "\r\n") {
			return errors.New("invalid TUTOR_APPLICATION_EMAIL")
		}
	}
	if c.TutorApplicationOwnerEmail != "" {
		address, err := mail.ParseAddress(c.TutorApplicationOwnerEmail)
		if err != nil || address.Address != c.TutorApplicationOwnerEmail || strings.ContainsAny(c.TutorApplicationOwnerEmail, "\r\n") {
			return errors.New("invalid TUTOR_APPLICATION_OWNER_EMAIL")
		}
	}
	if c.TelegramBridgeSecret != "" || c.TelegramBridgeChatID != 0 {
		if c.TutorApplicationOwnerEmail == "" || c.TelegramBridgeChatID <= 0 || !telegramPairingCode.MatchString(c.TelegramBridgeSecret) {
			return errors.New("telegram bridge requires an owner email, a private chat ID and a dedicated 32–64 character URL-safe secret")
		}
		if c.TelegramBridgeSecret == c.TutorApplicationTelegramPairingCode {
			return errors.New("telegram bridge and Telegram pairing must use separate secrets")
		}
	}
	if c.TutorApplicationTelegramChatID < 0 {
		return errors.New("TUTOR_APPLICATION_TELEGRAM_CHAT_ID must be a positive private chat ID")
	}
	if c.TutorApplicationTelegramToken != "" || c.TutorApplicationTelegramChatID != 0 || c.TutorApplicationTelegramPairingCode != "" {
		if c.TutorApplicationOwnerEmail == "" || c.TutorApplicationTelegramToken == "" || (c.TutorApplicationTelegramChatID == 0 && c.TutorApplicationTelegramPairingCode == "") {
			return errors.New("telegram notifications require an owner email, a bot token and a private chat ID or pairing code")
		}
		if c.TutorApplicationTelegramChatID != 0 && c.TutorApplicationTelegramPairingCode != "" {
			return errors.New("set one of TUTOR_APPLICATION_TELEGRAM_CHAT_ID and TUTOR_APPLICATION_TELEGRAM_PAIRING_CODE")
		}
		if c.TutorApplicationTelegramPairingCode != "" && !telegramPairingCode.MatchString(c.TutorApplicationTelegramPairingCode) {
			return errors.New("invalid TUTOR_APPLICATION_TELEGRAM_PAIRING_CODE")
		}
		if !telegramBotToken.MatchString(c.TutorApplicationTelegramToken) {
			return errors.New("invalid TUTOR_APPLICATION_TELEGRAM_TOKEN")
		}
	}
	if c.TelegramApplicationActions {
		if c.TelegramBridgeSecret == "" || c.TutorApplicationTelegramChatID <= 0 || c.TutorApplicationTelegramChatID != c.TelegramBridgeChatID {
			return errors.New("application actions in Telegram require the bridge and the same fixed private chat for notifications and commands")
		}
		origin, err := url.Parse(c.AppPublicURL)
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
			return errors.New("application actions in Telegram require an HTTPS application origin")
		}
	}
	if err := c.LearningTelegram.validate(c.AppEnv); err != nil {
		return err
	}
	if c.LearningTelegram.Enabled() {
		if !isHTTPSOrigin(c.AppPublicURL) {
			return errors.New("learning Telegram requires an HTTPS APP_PUBLIC_URL origin")
		}
		oldBotID, _, _ := strings.Cut(c.TutorApplicationTelegramToken, ":")
		newBotID, _, _ := strings.Cut(c.LearningTelegram.BotToken, ":")
		if c.LearningTelegram.LinkSecret == c.TelegramBridgeSecret ||
			c.LearningTelegram.LinkSecret == c.TutorApplicationTelegramPairingCode {
			return errors.New("learning Telegram requires its own link secret")
		}
		if c.LearningTelegram.UseBridge {
			if !c.TelegramApplicationActions || c.TutorApplicationTelegramToken != c.LearningTelegram.BotToken {
				return errors.New("learning Telegram bridge mode requires the existing Telegram bridge and the same bot token")
			}
		} else if oldBotID == newBotID {
			return errors.New("a separate learning Telegram process requires its own bot token")
		}
	}
	if err := c.LearningVK.validate(c.AppEnv); err != nil {
		return err
	}
	if c.LearningVK.Enabled() {
		if !isHTTPSOrigin(c.AppPublicURL) {
			return errors.New("learning VK requires an HTTPS APP_PUBLIC_URL origin")
		}
		if c.LearningVK.LinkSecret == c.LearningTelegram.LinkSecret ||
			c.LearningVK.LinkSecret == c.TelegramBridgeSecret ||
			c.LearningVK.LinkSecret == c.TutorApplicationTelegramPairingCode {
			return errors.New("learning VK requires its own link secret")
		}
	}
	if err := c.ValidateBotInternal(); err != nil {
		return err
	}
	if c.RequireEmailVerification {
		u, err := url.Parse(c.AppPublicURL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (u.Scheme != "http" || c.AppEnv == "production")) {
			return errors.New("invalid APP_PUBLIC_URL")
		}
		found := false
		for _, origin := range c.CORSAllowedOrigins {
			if strings.TrimRight(origin, "/") == strings.TrimRight(c.AppPublicURL, "/") {
				found = true
			}
		}
		if !found {
			return errors.New("APP_PUBLIC_URL must be an allowed application origin")
		}
		if _, _, err := net.SplitHostPort(c.SMTPAddr); err != nil {
			return errors.New("SMTP_ADDR must be host:port (STARTTLS port, normally 587)")
		}
		if address, err := mail.ParseAddress(c.SMTPFrom); err != nil || address.Address != c.SMTPFrom || strings.ContainsAny(c.SMTPFrom, "\r\n") {
			return errors.New("invalid SMTP_FROM")
		}
	}
	if _, err := url.Parse(c.DatabaseURL); err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func splitCSV(value string) []string {
	var out []string
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func parseInt64(value string, fallback int64) int64 {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
