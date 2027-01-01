package slackapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// maxAge is how far from now a request's time may be.
const maxAge = 5 * time.Minute

// Signed reports whether Slack signed body, as it was received, at the time
// at, and that is near now
// (docs.slack.dev/authentication/verifying-requests-from-slack).
func (a App) Signed(at, signature string, body []byte, now time.Time) bool {
	seconds, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return false
	}
	if age := now.Sub(time.Unix(seconds, 0)); age > maxAge || age < -maxAge {
		return false
	}
	given, err := hex.DecodeString(strings.TrimPrefix(signature, "v0="))
	if err != nil || !strings.HasPrefix(signature, "v0=") {
		return false
	}
	held := false
	for _, secret := range a.SigningSecrets {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte("v0:" + at + ":"))
		mac.Write(body)
		held = hmac.Equal(mac.Sum(nil), given) || held
	}
	return held
}
