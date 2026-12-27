package authn

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SignInChangeTold is how long a change to an account's ways to sign in
// is told on its sign-ins.
const SignInChangeTold = 30 * 24 * time.Hour

// WayTrusted is how long an account has a way before a sign-in by it takes
// off one that was there first, and an address before a code mailed to it
// replaces the password of an older username (garam ADR-0462 decisions 6
// and 7): long enough for who owns the account to see that it was added.
const WayTrusted = 7 * 24 * time.Hour

// The reasons of the refusals below.
const (
	ReasonAccountElsewhere = "account_elsewhere"
	ReasonWayElsewhere     = "way_elsewhere"
	ReasonWayExists        = "way_exists"
	ReasonLastWay          = "last_way"
	ReasonSignInOtherWay   = "sign_in_other_way"
	ReasonWayAddedRecently = "way_added_recently"
)

var (
	// ErrWayElsewhere and ErrWayExists refuse adding a way that leads to
	// another account, and one of a kind the account has. Accounts are not
	// merged.
	ErrWayElsewhere = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: ReasonWayElsewhere}, "another account signs in this way; accounts are not merged")
	ErrWayExists = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: ReasonWayExists}, "this account signs in this way already")
	// ErrLastWay refuses taking off the only way in.
	ErrLastWay = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonLastWay}, "this is the only way to sign in to the account")
	// ErrSignInOtherWay refuses taking a way off to who signed in by it:
	// signing in by another one shows that they still can.
	ErrSignInOtherWay = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: ReasonSignInOtherWay}, "sign in another way to take this one off")
	// ErrWayAddedRecently refuses taking off a way to who signed in by one
	// that was added after it, within WayTrusted.
	ErrWayAddedRecently = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: ReasonWayAddedRecently}, "the way you signed in by takes off the ones before it seven days after it was added")
	// ErrAddressAddedRecently refuses replacing the password a username had
	// before the account got its address, within WayTrusted of that.
	ErrAddressAddedRecently = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: ReasonWayAddedRecently}, "this address replaces the username's password seven days after it was added")
	// ErrChangeSignInAgain refuses a change to a sign-in older than
	// user.FreshSignIn.
	ErrChangeSignInAgain = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: user.ReasonSignInAgain}, "sign in again to change how you sign in")
	// ErrPasswordNeeded and ErrPasswordKept refuse an address added to an
	// account without a password and none given, and one given to an account
	// that keeps its own.
	ErrPasswordNeeded = errorx.New(errorx.KindInvalidArgument, "an account without a password is given one with its address")
	ErrPasswordKept   = errorx.New(errorx.KindInvalidArgument, "this account has a password and keeps it")
)

// ErrAccountElsewhere refuses making an account, or replacing a password,
// for a person whose address other accounts have, and names how those are
// signed in to. Only who proved the mailbox is answered it.
type ErrAccountElsewhere struct{ Kinds []SignInKind }

var errAccountElsewhere = errorx.NewWithReason(errorx.KindAlreadyExists,
	errorx.Reason{Code: ReasonAccountElsewhere}, "an account signed in to another way has this address")

func (e *ErrAccountElsewhere) Error() string { return errAccountElsewhere.Error() }

// Unwrap makes e the refusal its reason names.
func (e *ErrAccountElsewhere) Unwrap() error { return errAccountElsewhere }

// SignInAddition is a way to add to an account, already proven.
type SignInAddition struct {
	SignIn  SignIn
	Address *VerifiedAddress
	// Verifier is the password an email way brings, and empty where the
	// account keeps the one it has.
	Verifier Verifier
}

// AccountSignIn is a way an account has.
type AccountSignIn struct {
	Kind    SignInKind
	AddedAt time.Time
}

// SignInChange is a way added to an account or taken off.
type SignInChange struct {
	Kind  SignInKind
	Added bool
	At    time.Time
}

// CheckRemoval answers why a sign-in that came by by may not take off off
// the ways an account has, as they are at now, or nil. A caller holds the
// account from reading them until the way is gone.
func CheckRemoval(ways []AccountSignIn, by, off SignInKind, now time.Time) error {
	find := func(kind SignInKind) int {
		return slices.IndexFunc(ways, func(w AccountSignIn) bool { return w.Kind == kind })
	}
	taken, came := find(off), find(by)
	switch {
	case taken < 0:
		return ErrSignInNotFound
	case len(ways) == 1:
		return ErrLastWay
	case came < 0 || came == taken:
		return ErrSignInOtherWay
	case ways[taken].AddedAt.Before(ways[came].AddedAt) && now.Sub(ways[came].AddedAt) < WayTrusted:
		return ErrWayAddedRecently
	}
	return nil
}

// CheckReset answers why a code mailed to the address of an account does
// not replace its password, as its ways are at now, or nil. The address
// shares it with a username, so one just added would change the older way.
func CheckReset(ways []AccountSignIn, now time.Time) error {
	added := func(kind SignInKind) (time.Time, bool) {
		i := slices.IndexFunc(ways, func(w AccountSignIn) bool { return w.Kind == kind })
		if i < 0 {
			return time.Time{}, false
		}
		return ways[i].AddedAt, true
	}
	address, _ := added(SignInEmail)
	username, has := added(SignInUsername)
	if has && username.Before(address) && now.Sub(address) < WayTrusted {
		return ErrAddressAddedRecently
	}
	return nil
}

// VerifiedAddress is an address whose mailbox a way to sign in proved.
type VerifiedAddress struct {
	Hash mail.Hash
	// Relayed says it is Apple's own, which forwards to the person's. No
	// invitation is matched by it.
	Relayed bool
	// Vouched says the way proves that its person holds the mailbox now,
	// so that they are told which accounts have it.
	Vouched bool
}

// signInChanges is the part of SignInStore that changes the ways of an
// account that exists.
type signInChanges interface {
	// List answers the ways of who's account, the oldest first.
	List(ctx context.Context, who grn.GRN) ([]AccountSignIn, error)
	// Add adds a to the account of on and records it. It ends no sign-in.
	// It answers ErrWayElsewhere, ErrWayExists, ErrPasswordNeeded,
	// ErrPasswordKept, user.ErrAccountClosing, or ErrSessionNotFound where
	// the sign-in of on ended meanwhile, and has changed nothing.
	Add(ctx context.Context, on *Session, a SignInAddition) error
	// Remove takes kind off the account of on, erases a password nothing
	// asks for any more, ends every sign-in that came by it or by a way
	// that is not known, which on is neither of, and records it. It answers what
	// CheckRemoval does, or user.ErrAccountClosing or ErrSessionNotFound as
	// Add does, and has changed nothing. Of two at once the second sees what
	// the first left.
	Remove(ctx context.Context, on *Session, kind SignInKind) error
	// EndSignIns ends, as Remove does, the sign-ins made by signIn up to
	// until, and what is held of it since before, and leaves the way. It
	// ends none where signIn leads to no account.
	EndSignIns(ctx context.Context, signIn SignIn, until time.Time) error
	// Changes answers the changes of who's within SignInChangeTold, the
	// newest first.
	Changes(ctx context.Context, who grn.GRN) ([]SignInChange, error)
}
