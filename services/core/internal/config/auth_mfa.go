package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

func loadAuthMFA(cfg *Config) error {
	var err error
	cfg.AuthMFAKey, err = loadOptionalAuthKey("AUTH_MFA_KEY")
	if err != nil {
		return err
	}
	cfg.AuthMailKey, err = loadOptionalAuthKey("AUTH_MAIL_KEY")
	if err != nil {
		return err
	}
	switch getEnv("REQUIRE_PRIVILEGED_MFA", "false") {
	case "false":
	case "true":
		if len(cfg.AuthMFAKey) == 0 {
			return fmt.Errorf("REQUIRE_PRIVILEGED_MFA requires AUTH_MFA_KEY or AUTH_MFA_KEY_FILE")
		}
		cfg.RequirePrivilegedMFA = true
	default:
		return fmt.Errorf("REQUIRE_PRIVILEGED_MFA must be true or false")
	}
	return nil
}

func loadOptionalAuthKey(name string) ([]byte, error) {
	value, path := os.Getenv(name), os.Getenv(name+"_FILE")
	if path != "" {
		if value != "" {
			return nil, fmt.Errorf("set only %s or %s_FILE", name, name)
		}
		data, err := os.ReadFile(path) // #nosec G304 G703 -- The operator configures the secret-file path in the process environment.
		if err != nil || strings.TrimSpace(string(data)) == "" {
			return nil, fmt.Errorf("could not read a key from %s_FILE", name)
		}
		value = strings.TrimSpace(string(data))
	}
	if value == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(decoded) != 32 {
		return nil, fmt.Errorf("%s must be a base64-encoded 32-byte key", name)
	}
	return decoded, nil
}
