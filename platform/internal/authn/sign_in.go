package authn

import (
	"context"
	"crypto/sha256"
	"regexp"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SignInKind is what a way to sign in is.
type SignInKind string

// The ways to sign in (garam ADR-0421 decision 1). A provider's is its
// Provider.Name.
const (
	SignInGoogle   SignInKind = "google"
	SignInApple    SignInKind = "apple"
	SignInUsername SignInKind = "username"
	SignInEmail    SignInKind = "email"
)

// LocalPrefix opened the identifier of an account with a username
// before identifiers were drawn. No provider may assert a subject under
// it: that subject would be such an account's former identifier
// (ADR-0041).
const LocalPrefix = "local-"

// SignIn is one way to sign in, which leads to one account. It keeps the
// hash of the provider's subject, the username or the address, so no log
// line and no row carries the value.
type SignIn struct {
	Kind SignInKind
	Hash [sha256.Size]byte
	// Former is the GRN an account with this way had before identifiers
	// were drawn, and zero where there was none.
	Former grn.GRN
}

// The subjects whose accounts had them as their identifier: Google's
// decimal number and AppleSubject's.
var (
	googleSubject = regexp.MustCompile(`^[0-9]{1,64}$`)
	appleSubject  = regexp.MustCompile(`^` + AppleSubjectPrefix + `[0-9a-f]{32}$`)
)

// ErrSubjectInvalid refuses a provider that names nobody.
var ErrSubjectInvalid = errorx.New(errorx.KindUnauthenticated, "the provider named no subject")

// ProviderSignIn is signing in with the provider that asserted subject.
func ProviderSignIn(provider, subject string) (SignIn, error) {
	if subject == "" {
		return SignIn{}, ErrSubjectInvalid
	}
	w := SignIn{Kind: SignInKind(provider), Hash: sha256.Sum256([]byte(subject))}
	if (w.Kind == SignInGoogle && googleSubject.MatchString(subject)) ||
		(w.Kind == SignInApple && appleSubject.MatchString(subject)) {
		w.Former = userGRN(subject)
	}
	return w, nil
}

// ErrUsernameInvalid refuses a username that cannot name an account.
// It names the rule and never the value sent.
var ErrUsernameInvalid = errorx.New(errorx.KindInvalidArgument, "username must be lowercase letters, digits or '-'")

// UsernameSignIn is signing in with a username, or ErrUsernameInvalid.
// What a username may be is what its account's identifier could hold
// before identifiers were drawn.
func UsernameSignIn(username string) (SignIn, error) {
	former := userGRN(LocalPrefix + username)
	if username == "" || former.Validate() != nil {
		return SignIn{}, ErrUsernameInvalid
	}
	return SignIn{Kind: SignInUsername, Hash: sha256.Sum256([]byte(username)), Former: former}, nil
}

// EmailSignIn is signing in with an email address and a password.
func EmailSignIn(address mail.Address) SignIn {
	return SignIn{Kind: SignInEmail, Hash: mail.HashOf(address)}
}

// PasswordSignIn is signing in as whoever typed names: a value with `@`
// is an address and any other a username. It answers too the one form of
// that name, which wrong passwords are counted by, and refuses a value
// that can name no account.
func PasswordSignIn(typed string) (SignIn, string, error) {
	if !strings.Contains(typed, "@") {
		signIn, err := UsernameSignIn(typed)
		return signIn, typed, err
	}
	address, err := mail.ParseAddress(typed)
	if err != nil {
		return SignIn{}, "", err
	}
	return EmailSignIn(address), address.Mailbox(), nil
}

func userGRN(id string) grn.GRN { return grn.New(grn.RootOwner, user.ServiceType, id) }

var (
	// ErrSignInNotFound says no account is signed in to this way.
	ErrSignInNotFound = errorx.New(errorx.KindNotFound, "no account signs in this way")
	// ErrSignInTaken refuses making an account for a way to sign in that
	// leads to one.
	ErrSignInTaken = errorx.New(errorx.KindAlreadyExists, "an account signs in this way already")
)

// ReasonAgeUnconfirmed is why ErrAgeUnconfirmed refuses.
const ReasonAgeUnconfirmed = "age_unconfirmed"

// ErrAgeUnconfirmed refuses making an account for a person who did not
// confirm that they are of the age one takes.
var ErrAgeUnconfirmed = errorx.NewWithReason(errorx.KindInvalidArgument,
	errorx.Reason{Code: ReasonAgeUnconfirmed}, "an account is made for a person who confirmed they are 14 or older")

// Account is an account to make: its user, the way its person signs in,
// and what that way brings.
type Account struct {
	User   *user.User
	SignIn SignIn
	// Verifier is the password's, and empty where the way has none.
	Verifier Verifier
	// Address is the address the way verified, or nil.
	Address *VerifiedAddress
}

// SignInStore persists which account each way to sign in leads to.
type SignInStore interface {
	// Find answers the account signIn leads to, or ErrSignInNotFound. An
	// account whose identifier is signIn's former one, and that has no
	// way to sign in yet, is given this one.
	Find(ctx context.Context, signIn SignIn) (grn.GRN, error)
	// CreateAccount writes the account whole, or ErrSignInTaken and
	// nothing. Of two that come at once for one way, one is made.
	CreateAccount(ctx context.Context, a Account) error
	// RecordAddress keeps the address signIn verified this time in place of
	// the last one, and a nil address forgets it.
	RecordAddress(ctx context.Context, signIn SignIn, address *VerifiedAddress) error
	// KindsOf answers how the accounts that have address are signed in to,
	// each kind once.
	KindsOf(ctx context.Context, address mail.Hash) ([]SignInKind, error)
	// HasAddress reports whether a way of who's account has address.
	HasAddress(ctx context.Context, who grn.GRN, address mail.Hash) (bool, error)
	signInChanges
}
