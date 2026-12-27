// Package authn owns authentication: the OAuth provider abstraction
// and the sessions issued after a successful sign-in.
//
// Providers implement Provider: Google (google.go). Adding a provider
// is a new file and a new entry in the provider map at the wiring
// site — call sites depend only on the Provider interface.
package authn

import (
	"fmt"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrSessionNotFound is returned when a session token is unknown or
// expired.
var ErrSessionNotFound = errorx.New(errorx.KindNotFound, "session not found")

// ErrRefreshTokenNotLive is returned when a CLI session's refresh token
// is unknown, lapsed or already spent. One answer covers the three.
var ErrRefreshTokenNotLive = errorx.New(errorx.KindUnauthenticated, "refresh token not live")

// ErrOAuthStateNotLive is returned when a login state was never
// issued, has expired, or has already been consumed. One answer covers
// the three: whoever presented the state is told it buys nothing, and
// not which of the three it is.
var ErrOAuthStateNotLive = errorx.New(errorx.KindUnauthenticated, "oauth state not live")

// ErrOAuthStateRateLimited is returned when a login state is issued
// while MaxLiveOAuthStates are already live.
var ErrOAuthStateRateLimited = errorx.New(errorx.KindResourceExhausted, "oauth state issue rate exceeded")

// MaxLiveOAuthStates bounds the states live at one time, and with them
// the write rate an unauthenticated caller can drive on
// /auth/login/{provider}: a state lives at most one flow lifetime, so
// no caller moves the table past this many writes per lifetime. The
// store enforces it where the write happens — in the database the
// processes share — so the bound holds however many replicas serve the
// endpoint, and keys on no client address a proxy or a spoofed header
// could bend (ADR-0030).
const MaxLiveOAuthStates = 1024

// ErrPasswordCredentialNotFound is returned when a user has no
// password credential. It never reaches a caller of the sign-in
// endpoint, which answers ErrPasswordRejected for a username no
// credential belongs to (ADR-0041).
var ErrPasswordCredentialNotFound = errorx.New(errorx.KindNotFound, "password credential not found")

// ErrPasswordAttemptRateLimited is returned when a password
// verification is recorded while one of its bounds is full.
var ErrPasswordAttemptRateLimited = errorx.New(errorx.KindResourceExhausted, "password attempt rate exceeded")

// ErrPasswordRejected is the single answer to a password that does not
// verify and to a username no credential belongs to. Telling the two
// apart would publish the account list, so one error covers both and
// names neither (ADR-0041).
var ErrPasswordRejected = errorx.New(errorx.KindUnauthenticated, "username or password is incorrect")

// ErrNoPassword refuses a password change on an account that signs in
// by a provider and holds no password (ADR-0378).
var ErrNoPassword = errorx.New(errorx.KindFailedPrecondition, "this account has no password")

// ErrPasswordTooShort and ErrPasswordTooLong refuse a password at
// registration. Neither carries what was sent.
var (
	ErrPasswordTooShort = errorx.New(errorx.KindInvalidArgument, fmt.Sprintf("password must be at least %d characters", MinPasswordLength))
	ErrPasswordTooLong  = errorx.New(errorx.KindInvalidArgument, fmt.Sprintf("password must be at most %d bytes", MaxPasswordLength))
)

// Identity is the authenticated identity asserted by a Provider.
type Identity struct {
	Subject string
	// Nickname is the name the provider gives the person, or empty: the
	// subject is never shown in its place.
	Nickname string
	// VerifiedEmail is the address the provider says it verified the
	// person holds, or empty where it verified none. garam keeps only
	// its hash, to match invitations mailed to it (ADR-0359) and to tell
	// the person of the account that has it (garam ADR-0462).
	VerifiedEmail string
	// EmailRelayed says the address is Apple's own, which forwards to the
	// person's.
	EmailRelayed bool
	// EmailVouched says the provider is authoritative for the address: that
	// the person holds it now, and not that they once did.
	EmailVouched bool
	// Grant is what the provider takes to revoke garam's access, and empty
	// where it gave none.
	Grant string
}
