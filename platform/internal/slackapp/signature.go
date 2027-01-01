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

// Headed reports whether a request says a time near now and a signature of
// the form Slack signs in. It says nothing of who signed it.
func Headed(at, signature string, now time.Time) bool {
	_, headed := given(at, signature, now)
	return headed
}

// given is the signature of a request that is Headed.
func given(at, signature string, now time.Time) ([]byte, bool) {
	seconds, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return nil, false
	}
	if age := now.Sub(time.Unix(seconds, 0)); age > maxAge || age < -maxAge {
		return nil, false
	}
	digits, versioned := strings.CutPrefix(signature, "v0=")
	sum, err := hex.DecodeString(digits)
	return sum, versioned && err == nil && len(sum) == sha256.Size
}

// Signed reports whether Slack signed body, as it was received, at the time
// at, and that is near now
// (docs.slack.dev/authentication/verifying-requests-from-slack).
func (a App) Signed(at, signature string, body []byte, now time.Time) bool {
	signed, headed := given(at, signature, now)
	if !headed {
		return false
	}
	held := false
	for _, secret := range a.SigningSecrets {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte("v0:" + at + ":"))
		mac.Write(body)
		held = hmac.Equal(mac.Sum(nil), signed) || held
	}
	return held
}
