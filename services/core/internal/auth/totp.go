package auth

import (
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 uses HMAC-SHA1 for interoperability.
	"encoding/binary"
	"fmt"
	"time"
)

// VerifyTOTP accepts one clock step of drift and rejects a step already used for this account.
func VerifyTOTP(secret []byte, code string, now time.Time, lastCounter int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / 30
	for counter := step + 1; counter >= step-1; counter-- {
		if counter >= 0 && counter > lastCounter && hmac.Equal([]byte(TOTPCode(secret, counter)), []byte(code)) {
			return counter, true
		}
	}
	return 0, false
}

func TOTPCode(secret []byte, counter int64) string {
	if counter < 0 {
		return ""
	}
	var value [8]byte
	binary.BigEndian.PutUint64(value[:], uint64(counter))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(value[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 15
	number := (binary.BigEndian.Uint32(digest[offset:]) & 0x7fffffff) % 1_000_000
	return fmt.Sprintf("%06d", number)
}
