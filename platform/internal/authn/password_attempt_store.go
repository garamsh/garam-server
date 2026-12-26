package authn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// PasswordAttemptWindow is how long a verification that failed holds its
// slot in every bound (ADR-0415).
const PasswordAttemptWindow = 10 * time.Minute

const (
	// MaxLivePasswordAttempts bounds the sign-ins live in one deployment.
	// It is the last resort, for what no bound below holds: a caller with
	// many addresses. A verification that succeeds releases its own
	// attempt, so only failures accumulate.
	MaxLivePasswordAttempts = 8192
	// MaxPasswordAttemptsPerNetwork bounds those of one Client.Network,
	// which one customer or a building may hold.
	MaxPasswordAttemptsPerNetwork = 500
	// MaxPasswordAttemptsPerClient bounds those of one Client.Address,
	// which an office may share.
	MaxPasswordAttemptsPerClient = 100
	// MaxPasswordAttemptsPerHolder bounds those for one username from one
	// client address, and the changes of a password by one sign-in.
	MaxPasswordAttemptsPerHolder = 10
	// MaxPasswordAttemptsPerNameAndNetwork bounds those for one username
	// from one Client.Network, whose holder has many client addresses, so
	// that it does not fill MaxPasswordAttemptsPerName alone either.
	MaxPasswordAttemptsPerNameAndNetwork = 50
	// MaxPasswordAttemptsPerName bounds the sign-ins as one username from
	// everywhere. It is loose, so that no client fills it alone and keeps
	// the account's holder out.
	MaxPasswordAttemptsPerName = 500
	// MaxPasswordAttemptsPerAccount bounds the changes of one account's
	// password by all of its sign-ins, and apart from them the sign-ins to
	// it from all of its known browsers.
	MaxPasswordAttemptsPerAccount = 100
)

// ErrAttemptsBusy answers an attempt that waited for others being
// recorded for as long as one waits. Nothing was recorded, and the
// request may be sent again.
var ErrAttemptsBusy = errorx.New(errorx.KindUnavailable, "too many attempts at once, try again")

// Client is where a request came from, for the bounds kept per client.
type Client struct {
	// Address is an IPv4 address or the /64 of an IPv6 one.
	Address string
	// Network is the /48 of an IPv6 address, which a network may hand one
	// customer whole, and "" for an IPv4 one.
	Network string
}

// PasswordAttempt is one password verification and whose it is.
type PasswordAttempt struct {
	ID string
	// Client is where a sign-in came from. It is zero for a password
	// change and a sign-in from a known browser, which are counted for
	// Holder and Name alone, so no stranger's tries stop one.
	Client Client
	// Holder is what MaxPasswordAttemptsPerHolder is counted for. It is a
	// hash, as what is typed as a username may be a password.
	Holder string
	// Name is a hash of the username a sign-in names, or of the account
	// whose password is changed.
	Name string
}

// NewSignInAttempt is a sign-in as username from client. It is one
// whether or not there is such an account.
func NewSignInAttempt(id string, client Client, username string) PasswordAttempt {
	return PasswordAttempt{ID: id, Client: client,
		Holder: holderOf("sign-in", client.Address, username), Name: holderOf("name", "", username)}
}

// NewKnownAttempt is a sign-in as username from browser, a KnownBrowser
// of the account it names.
func NewKnownAttempt(id, browser, username string) PasswordAttempt {
	return PasswordAttempt{ID: id, Holder: holderOf("browser", browser, ""), Name: holderOf("known", "", username)}
}

// NewChangeAttempt is a change of account's password under signIn, a
// Session.SignIn, so that opening more sessions from one sign-in opens no
// more tries.
func NewChangeAttempt(id, signIn, account string) PasswordAttempt {
	return PasswordAttempt{ID: id, Holder: holderOf("change", signIn, ""), Name: holderOf("account", "", account)}
}

// Apart reports whether a is counted for its Holder and its Name alone.
func (a PasswordAttempt) Apart() bool { return a.Client.Address == "" }

// MaxPerName is the bound a.Name is held to.
func (a PasswordAttempt) MaxPerName() int64 {
	if a.Apart() {
		return MaxPasswordAttemptsPerAccount
	}
	return MaxPasswordAttemptsPerName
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
	// Attempts recorded at once do not pass a bound together, and one that
	// waited too long for the others is ErrAttemptsBusy. What lapsed is
	// counted in no bound, and goes with the next record.
	Record(ctx context.Context, a PasswordAttempt) error
	// Release frees a recorded attempt's slot. Releasing an unknown
	// attempt is not an error.
	Release(ctx context.Context, attempt string) error
}
