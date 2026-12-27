package authn

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// SessionStore persists sessions by the hash of their bearer token.
// Expired sessions behave as absent.
type SessionStore interface {
	// Create persists a new session for the raw token.
	Create(ctx context.Context, token string, s *Session) error
	// CreateByPassword persists a new session for the raw token where held
	// is still the verifier of its user, and answers ErrPasswordRejected
	// where another replaced it since the password was checked. A
	// replacement that comes at the same time ends the session or keeps it
	// from being made.
	CreateByPassword(ctx context.Context, token string, s *Session, held Verifier) error
	// CreateDevice persists a device session of user signed in now, in
	// garam's own app.
	CreateDevice(ctx context.Context, user grn.GRN, d DeviceOpening) error
	// CreateDeviceByPassword is CreateByPassword for a device session of
	// user in garam's own app.
	CreateDeviceByPassword(ctx context.Context, user grn.GRN, d DeviceOpening, held Verifier) error
	// Get returns the live session for the raw token, ErrSessionNotFound,
	// or user.ErrAccountClosing where its account is being deleted. A
	// session of the chat is not found, by this and every read but
	// GetWithChat.
	Get(ctx context.Context, token string) (*Session, error)
	// GetWithChat is Get for the few routes a session of the chat
	// reaches.
	GetWithChat(ctx context.Context, token string) (*Session, error)
	// GetClosing is Get for what an account being deleted may still do:
	// read its deletion and take it back (garam ADR-0420 decision 6).
	GetClosing(ctx context.Context, token string) (*Session, error)
	// Delete ends the sign-in the raw token's session belongs to: that
	// session, the sign-in it was opened from, and every session a web
	// client opened from that sign-in (garam ADR 0340).
	Delete(ctx context.Context, token string) error
	// MakeChatSignOut keeps value for ChatSignOutTTL beside each live
	// chat session of the sign-in the browser session of token belongs
	// to, and answers whether there was one (ADR-0460).
	MakeChatSignOut(ctx context.Context, token, value string) (bool, error)
	// SpendChatSignOut spends value for the chat session of token, ended
	// or not, or answers ErrChatSignOutNotLive.
	SpendChatSignOut(ctx context.Context, token, value string) error
	// Refresh spends a live CLI session's refresh token, one no key is
	// bound to, for next, both
	// tokens replaced in one write, and answers the session, or
	// ErrRefreshTokenNotLive (ADR-0120), which an account being deleted is
	// answered too, as RefreshDevice answers it.
	Refresh(ctx context.Context, refresh string, next CLITokens) (*Session, error)
	// RefreshDevice spends a device session's refresh token for next,
	// both tokens replaced and the last use moved in one write, but only
	// where key is the thumbprint the session is bound to; a token
	// presented with another key stays unspent. It answers the session,
	// or ErrRefreshTokenNotLive (ADR-0362 decision 8). The token spent is
	// taken once more within a minute, until the next one is spent
	// (ADR-0458).
	RefreshDevice(ctx context.Context, refresh, client, key string, next CLITokens) (*Session, error)
	// List answers the user's sessions anything is still live in,
	// newest first.
	List(ctx context.Context, user grn.GRN) ([]*Session, error)
	// Revoke ends the sign-in the user's session id belongs to, as
	// Delete does, or answers
	// ErrSessionNotFound where the user holds none by that id.
	Revoke(ctx context.Context, user grn.GRN, id string) error
}
