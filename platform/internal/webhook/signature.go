package webhook

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// MaxBody is the most a request may carry, and MaxKeptBody how much of
	// it is kept.
	MaxBody     = 256 << 10
	MaxKeptBody = 32 << 10
	// Ping is the event a sender proves the address with, which starts
	// nothing.
	Ping = "ping"

	signaturePrefix = "sha256="
)

// event is what garam keeps of the event a request names, which no
// signature covers.
var event = regexp.MustCompile(`^[a-z_]{1,64}$`)

// noSecret is what a request to no webhook is checked against, so that
// it is answered after the same work.
var noSecret = NewSecret()

// NewSecret draws what a webhook's requests are signed with. The key of
// the signature is its text as the person was given it, not the bytes
// the text spells.
func NewSecret() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Signature answers the signature header names, and whether it is
// body's under secret. An empty secret, that of no webhook, signs
// nothing.
func Signature(secret, header string, body []byte) ([]byte, bool) {
	signs := secret != ""
	if !signs {
		secret = noSecret
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	sent, prefixed := strings.CutPrefix(header, signaturePrefix)
	given, err := hex.DecodeString(sent)
	right := hmac.Equal(given, mac.Sum(nil))
	return given, right && prefixed && err == nil && signs
}

// EventOf answers the event a header names, or nothing where it is not
// the name of one.
func EventOf(header string) string {
	if !event.MatchString(header) {
		return ""
	}
	return header
}

// KeptBody answers what is kept of a body, and whether more was sent.
// It is text: a byte that is not UTF-8, and NUL, which PostgreSQL's
// text and the reader of the request do not take, is U+FFFD. No
// character is cut.
func KeptBody(body []byte) ([]byte, bool) {
	kept := make([]byte, 0, min(len(body), MaxKeptBody))
	for len(body) > 0 {
		r, size := utf8.DecodeRune(body)
		if r == 0 {
			r = utf8.RuneError
		}
		if len(kept)+utf8.RuneLen(r) > MaxKeptBody {
			return kept, true
		}
		kept = utf8.AppendRune(kept, r)
		body = body[size:]
	}
	return kept, false
}
