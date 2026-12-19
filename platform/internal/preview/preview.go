// Package preview is the preview of a bot workspace's guest port
// (garam root ADR-0343, ADR-0346): the address each guest port of
// each Sandbox is served at, the sessions a person opens one in, and
// the host that serves it over the live channel.
package preview

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReasonUnconfigured is the reason of ErrUnconfigured.
const ReasonUnconfigured = "preview_unconfigured"

// ErrUnconfigured answers a preview asked of a garam that serves no
// preview host.
var ErrUnconfigured = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonUnconfigured},
	"this garam serves no preview")

// The lifetimes of a preview's code and session (garam root ADR-0343 decision 2).
const (
	// CodeLifetime is how long a code may be taken.
	CodeLifetime = time.Minute
	// SessionLifetime is how long a session lasts from its code.
	SessionLifetime = time.Hour
	// RecheckEvery is how often a session's person is asked again
	// whether they may read the bot, while the session is used.
	RecheckEvery = time.Minute
)

// subdomain is the label a preview host starts with:
// `{port}-{sandbox}`.
const subdomain = "preview."

var (
	sandboxKey = regexp.MustCompile(`^[0-9a-f]{32}$`)
	label      = regexp.MustCompile(`^([1-9][0-9]{0,4})-([0-9a-f]{32})$`)
	hostname   = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?\.)+[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
)

// ValidHost refuses a host setting that is not a lower-case DNS name of
// two labels or more, with no scheme, port or path. Empty is valid: no
// preview is served.
func ValidHost(host string) error {
	if host == "" || (hostname.MatchString(host) && len(host) <= 200) {
		return nil
	}
	return errorx.New(errorx.KindInvalidArgument, "the preview host is not a lower-case DNS name")
}

// SandboxKey answers a Sandbox UID as the address names it: without
// its hyphens, in lower case. It answers false for anything that is not
// a UID.
func SandboxKey(uid string) (string, bool) {
	key := strings.ToLower(strings.ReplaceAll(uid, "-", ""))
	return key, sandboxKey.MatchString(key)
}

// Target is one guest port of one Sandbox: what a preview host names.
type Target struct {
	Sandbox string
	Port    int
}

// Address answers the preview address of t below host, the deployment's
// setting: `https://{port}-{sandbox}.preview.<host>/`.
func Address(host string, t Target) string {
	return "https://" + Hostname(host, t) + "/"
}

// Hostname answers the preview host of t below host.
func Hostname(host string, t Target) string {
	return strconv.Itoa(t.Port) + "-" + t.Sandbox + "." + subdomain + host
}

// ParseHost answers the target a request's host names below host, and
// false where it names none. A port beyond 65535 names none.
func ParseHost(host, requestHost string) (Target, bool) {
	name := strings.ToLower(requestHost)
	if h, _, ok := strings.Cut(name, ":"); ok {
		name = h
	}
	first, ok := strings.CutSuffix(name, "."+subdomain+strings.ToLower(host))
	if !ok || host == "" {
		return Target{}, false
	}
	m := label.FindStringSubmatch(first)
	if m == nil {
		return Target{}, false
	}
	port, err := strconv.Atoi(m[1])
	if err != nil || port > 65535 {
		return Target{}, false
	}
	return Target{Sandbox: m[2], Port: port}, true
}

// Session is a person's preview session at one target: whose bot's
// workspace it shows and until when.
type Session struct {
	User      grn.GRN
	Org       grn.GRN
	Bot       string
	Workspace string
	Target    Target
	ExpiresAt time.Time
}

// Store keeps the preview sessions, by the hash of a code and of a
// token alone.
type Store interface {
	// Create keeps s under codeHash, takeable until codeExpiresAt, and
	// tokenHash, which nothing presents until the code is taken.
	Create(ctx context.Context, codeHash, tokenHash []byte, codeExpiresAt time.Time, s Session) error
	// Redeem takes the code of codeHash at t, setting the session's
	// token to tokenHash, and answers its session; false where no
	// session at t holds such a code that may still be taken.
	Redeem(ctx context.Context, codeHash, tokenHash []byte, t Target, now time.Time) (Session, bool, error)
	// Session answers the session of tokenHash at t, false where none
	// lasts at now.
	Session(ctx context.Context, tokenHash []byte, t Target, now time.Time) (Session, bool, error)
	// Delete forgets the session of tokenHash.
	Delete(ctx context.Context, tokenHash []byte) error
	// DeleteLapsed forgets every session lapsed at now.
	DeleteLapsed(ctx context.Context, now time.Time) error
}

// Sessions starts and finds preview sessions.
type Sessions struct {
	store Store
	now   func() time.Time
}

// NewSessions keeps sessions in store.
func NewSessions(store Store) *Sessions {
	return &Sessions{store: store, now: time.Now}
}

// Start opens a session of s's person at s's target, lasting
// SessionLifetime, and answers the one-time code that takes it.
func (ss *Sessions) Start(ctx context.Context, s Session) (string, error) {
	now := ss.now()
	if err := ss.store.DeleteLapsed(ctx, now); err != nil {
		return "", err
	}
	code, placeholder := secret(), secret()
	s.ExpiresAt = now.Add(SessionLifetime)
	if err := ss.store.Create(ctx, hash(code), hash(placeholder), now.Add(CodeLifetime), s); err != nil {
		return "", err
	}
	return code, nil
}

// Redeem takes code at t and answers the token of its session, and
// false where code takes none.
func (ss *Sessions) Redeem(ctx context.Context, code string, t Target) (string, Session, bool, error) {
	if code == "" {
		return "", Session{}, false, nil
	}
	token := secret()
	s, ok, err := ss.store.Redeem(ctx, hash(code), hash(token), t, ss.now())
	if err != nil || !ok {
		return "", Session{}, false, err
	}
	return token, s, true, nil
}

// Find answers the session token opens at t, false where none.
func (ss *Sessions) Find(ctx context.Context, token string, t Target) (Session, bool, error) {
	if token == "" {
		return Session{}, false, nil
	}
	return ss.store.Session(ctx, hash(token), t, ss.now())
}

// End forgets the session token opens.
func (ss *Sessions) End(ctx context.Context, token string) error {
	return ss.store.Delete(ctx, hash(token))
}

// secret answers 32 random bytes, URL-safe.
func secret() string {
	return base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// hash is what the store keeps of a code or a token.
func hash(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}
