package authn

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AuthorizationCodeTTL is how long an authorization code can be spent
// (garam ADR 0340): it crosses one redirect, from the issuer to the
// client that asked for it.
const AuthorizationCodeTTL = time.Minute

// ErrAuthorizationCodeNotLive is a code never issued, lapsed, already
// spent, or whose sign-in has ended. One answer covers them all, as
// for a login state.
var ErrAuthorizationCodeNotLive = errorx.New(errorx.KindUnauthenticated, "authorization code not live")

// AuthorizationCode is what a code is bound to besides the sign-in:
// what the token request that spends it must present again, and what
// the ID token it buys carries.
type AuthorizationCode struct {
	ClientID    string
	RedirectURI string
	// CodeChallenge is RFC 7636's S256 challenge.
	CodeChallenge string
	// Nonce is the authorization request's, empty where it sent none.
	Nonce string
	// Scope is the space-separated scope granted.
	Scope string
}

// SpentCode is a code a token request spent, with the sign-in it was
// issued on.
type SpentCode struct {
	AuthorizationCode
	// SignIn is the row id of the sign-in the code names.
	SignIn string
	User   grn.GRN
	// SignedInAt is when the person signed in: the ID token's
	// auth_time.
	SignedInAt time.Time
}

// AuthorizationCodeStore persists authorization codes by their hash,
// and opens the session a spent one buys (garam ADR 0340).
type AuthorizationCodeStore interface {
	// Issue records code for the sign-in the raw token's live browser
	// session belongs to, spendable until ttl runs out, or answers
	// ErrSessionNotFound where the token names no live browser session.
	Issue(ctx context.Context, token, code string, grant AuthorizationCode, ttl time.Duration) error
	// Spend deletes a live code and answers it, or answers
	// ErrAuthorizationCodeNotLive.
	Spend(ctx context.Context, code string) (*SpentCode, error)
	// IssueConfirmation is Issue for a sign-in that waits for the
	// person's word. A confirmation is no code: Spend never answers one,
	// nor SpendConfirmation a code.
	IssueConfirmation(ctx context.Context, token, confirmation string, grant AuthorizationCode,
		ttl time.Duration) error
	// SpendConfirmation deletes a live confirmation, or answers
	// ErrAuthorizationCodeNotLive.
	SpendConfirmation(ctx context.Context, confirmation string) error
	// OpenOfSignIn stores a browser session for the raw token, of the
	// sign-in's person and ending with it, or answers
	// ErrSessionNotFound where the sign-in has ended.
	OpenOfSignIn(ctx context.Context, signIn, token string) (*Session, error)
	// OpenDevice stores a session of user for the native client named
	// client, bound to key, the thumbprint its code redemption proved,
	// holding tokens, and reads it back for its id (ADR-0362 decision
	// 8). deviceName is what the client said it runs on, empty where it
	// said nothing.
	OpenDevice(ctx context.Context, user grn.GRN, client, key, deviceName string, signedIn time.Time,
		tokens CLITokens) (*Session, error)
}
