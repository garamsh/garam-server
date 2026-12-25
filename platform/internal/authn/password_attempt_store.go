package authn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// PasswordAttemptWindow is how long a verification that failed holds its
// slot in every bound (ADR-0415).
const PasswordAttemptWindow = 10 * time.Minute

const (
	// MaxLivePasswordAttempts bounds the password verifications live in one
	// deployment. It is the last resort, for what no bound below holds: a
	// caller with many addresses. A verification that succeeds releases its
	// own attempt, so only failures accumulate.
	MaxLivePasswordAttempts = 8192
	// MaxPasswordAttemptsPerClient bounds those of one client address,
	// which an office may share.
	MaxPasswordAttemptsPerClient = 100
	// MaxPasswordAttemptsPerHolder bounds those for one username from one
	// client address, and the changes of a password by one session.
	MaxPasswordAttemptsPerHolder = 10
	// MaxPasswordAttemptsPerName bounds the sign-ins as one username from
	// everywhere. It is loose, so that no client fills it alone and keeps
	// the account's holder out.
	MaxPasswordAttemptsPerName = 500
)

// PasswordAttempt is one password verification and whose it is.
type PasswordAttempt struct {
	ID string
	// Client is the address a sign-in came from, "" for a password change.
	Client string
	// Holder is what MaxPasswordAttemptsPerHolder is counted for. It is a
	// hash, as what is typed as a username may be a password.
	Holder string
	// Name is a hash of the username a sign-in names, "" for a password
	// change.
	Name string
}

// NewSignInAttempt is a sign-in as username from client. It is one
// whether or not there is such an account.
func NewSignInAttempt(id, client, username string) PasswordAttempt {
	return PasswordAttempt{ID: id, Client: client, Holder: holderOf("sign-in", client, username), Name: holderOf("name", "", username)}
}

// NewChangeAttempt is a password change by the session named.
func NewChangeAttempt(id, session string) PasswordAttempt {
	return PasswordAttempt{ID: id, Holder: holderOf("change", session, "")}
}

func holderOf(kind, of, name string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + of + "\x00" + name))
	return hex.EncodeToString(sum[:])
}

// PasswordAttemptStore bounds how many password verifications may be
// live at once, so that neither a password is guessed nor an Argon2id
// computation driven at the rate requests arrive. An attempt is recorded
// before any verifier is computed and released when one verifies.
type PasswordAttemptStore interface {
	// Record marks a live for PasswordAttemptWindow, or returns
	// ErrPasswordAttemptRateLimited where one of the bounds is full.
	// Attempts recorded at once do not pass a bound together. A refused
	// record still prunes what lapsed, so shedding load cannot wedge the
	// table.
	Record(ctx context.Context, a PasswordAttempt) error
	// Release frees a recorded attempt's slot. Releasing an unknown
	// attempt is not an error.
	Release(ctx context.Context, attempt string) error
}
