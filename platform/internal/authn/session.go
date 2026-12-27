package authn

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SessionKind tells a browser's session from a CLI's (ADR-0120) and
// from the chat's (ADR-0460).
type SessionKind string

const (
	SessionBrowser SessionKind = "browser"
	SessionCLI     SessionKind = "cli"
	// SessionChat is one of the chat's origin, which only
	// [SessionStore.GetWithChat] reads.
	SessionChat SessionKind = "chat"
)

// The lifetimes of a CLI session's two tokens (ADR-0120): the access
// token it presents as a bearer, and the refresh token that buys the
// next one and is spent doing so.
const (
	CLIAccessTTL  = time.Hour
	CLIRefreshTTL = 30 * 24 * time.Hour
	// DeviceRefreshTTL is how long a device's refresh token lives from
	// the session's last use (ADR-0362 decision 8): each refresh
	// replaces it, so a device used within 90 days never lapses.
	DeviceRefreshTTL = 90 * 24 * time.Hour
)

// Session is an authenticated session for a user: a browser's, held as
// the session cookie, or a CLI's, presented as a bearer (ADR-0005,
// ADR-0120). Every field is persisted on the row and exported: the type
// holds no invariant over them, so it is a data carrier (ADR-0069).
type Session struct {
	User      grn.GRN
	CreatedAt time.Time
	ExpiresAt time.Time
	// ID names the session to its user, who lists and revokes it; empty
	// before it is stored.
	ID string
	// SignIn is the ID of the session a person signed in with, which a
	// web client's session was opened from (garam ADR-0340): its own for
	// that one. Empty before it is stored.
	SignIn string
	// SignedInAt is when that sign-in was made. A read by token or by ID
	// answers it, and it is zero elsewhere.
	SignedInAt time.Time
	// SignedInBy is the way that sign-in came by, and empty for one made
	// before ways were kept.
	SignedInBy SignInKind
	Kind       SessionKind
	// Name is what a CLI said it runs on, empty where it said nothing.
	Name string
	// RefreshExpiresAt is when a CLI session's refresh token lapses,
	// zero for a browser's.
	RefreshExpiresAt time.Time
	// Key is the RFC 7638 thumbprint of the key a device's session is
	// bound to, empty for a session that is not a device's. Every
	// refresh proves it (ADR-0362 decision 8).
	Key string
	// DeviceName is what a device said it runs on, empty where it said
	// nothing or the session is not a device's.
	DeviceName string
	// LastUsedAt is when a device last redeemed its code or refreshed,
	// zero for a session that is not a device's.
	LastUsedAt time.Time
}

// NewSession constructs a Session that expires after ttl. Whoever stores
// one names the way it came by in SignedInBy.
func NewSession(userGRN grn.GRN, ttl time.Duration) *Session {
	now := time.Now().UTC()
	return &Session{User: userGRN, CreatedAt: now, ExpiresAt: now.Add(ttl), Kind: SessionBrowser}
}

// Expired reports whether the session is past its expiry at now.
func (s *Session) Expired(now time.Time) bool { return !now.Before(s.ExpiresAt) }

// NewToken returns a random session token. The raw token is the bearer
// secret stored in the cookie; only its hash is persisted.
func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "session token")
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// HashToken derives the persisted form of a raw secret — a session
// token, or the state a login issues. Only the hash reaches the
// database.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CLITokens are the two tokens a CLI session is answered with, shown
// once and stored as their hashes alone.
type CLITokens struct {
	Access           string
	Refresh          string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

// NewCLITokens draws a CLI session's tokens, lived from now.
func NewCLITokens(now time.Time) (CLITokens, error) {
	return newTokens(now, CLIRefreshTTL)
}

// NewDeviceTokens draws a device session's tokens, lived from now: the
// refresh token for [DeviceRefreshTTL].
func NewDeviceTokens(now time.Time) (CLITokens, error) {
	return newTokens(now, DeviceRefreshTTL)
}

func newTokens(now time.Time, refreshTTL time.Duration) (CLITokens, error) {
	access, err := NewToken()
	if err != nil {
		return CLITokens{}, err
	}
	refresh, err := NewToken()
	if err != nil {
		return CLITokens{}, err
	}
	now = now.UTC()
	return CLITokens{Access: access, Refresh: refresh,
		AccessExpiresAt: now.Add(CLIAccessTTL), RefreshExpiresAt: now.Add(refreshTTL)}, nil
}

// ChatSignOutTTL is how long the value of a sign-out for the chat's
// origin may be spent.
const ChatSignOutTTL = time.Minute

// ChatSignOutsPerSession is how many values may be live for one chat
// session at once.
const ChatSignOutsPerSession = 5

// ErrChatSignOutNotLive answers a value that was spent, has lapsed, was
// never made or was made for another session, all alike.
var ErrChatSignOutNotLive = errorx.New(errorx.KindNotFound, "no such sign-out")
