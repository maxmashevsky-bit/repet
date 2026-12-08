package auth

import (
	"testing"
	"time"
)

func TestTOTPVerificationAndReplay(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(59, 0)
	// The six-digit version of RFC 6238's first SHA-1 vector.
	if got := TOTPCode(secret, 1); got != "287082" {
		t.Fatalf("TOTP = %s", got)
	}
	if counter, ok := VerifyTOTP(secret, "287082", now, -1); !ok || counter != 1 {
		t.Fatalf("counter=%d accepted=%t", counter, ok)
	}
	if _, ok := VerifyTOTP(secret, "287082", now, 1); ok {
		t.Fatal("a used time step was accepted")
	}
	if _, ok := VerifyTOTP(secret, "287082", now.Add(60*time.Second), -1); ok {
		t.Fatal("a code from two steps ago was accepted")
	}
}
