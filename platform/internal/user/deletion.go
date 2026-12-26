package user

import (
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

const (
	// DeletionWait is how long an account stands, cut off, between the
	// request to delete it and its erasing (garam ADR-0420 decision 4).
	DeletionWait = 7 * 24 * time.Hour
	// FreshSignIn is how long after a person signs in they may ask for
	// their account to be deleted (garam ADR-0420 decision 2).
	FreshSignIn = 10 * time.Minute
)

// The reasons the refusals below carry (api/openapi.yaml `Error.reason`).
const (
	ReasonAccountClosing = "account_closing"
	ReasonAccountErasing = "account_erasing"
	ReasonSignInAgain    = "sign_in_again"
)

// Refusals of an account that is being deleted (garam ADR-0420).
var (
	// ErrAccountClosing refuses everything but reading the deletion, taking
	// it back and signing out to an account whose deletion was asked for.
	ErrAccountClosing = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: ReasonAccountClosing}, "this account is being deleted; keep it to go on using it")
	// ErrAccountErasing refuses signing in to, and keeping, an account whose
	// erasing has begun.
	ErrAccountErasing = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonAccountErasing}, "this account is being erased")
	// ErrSignInAgain refuses a deletion to a sign-in older than FreshSignIn.
	ErrSignInAgain = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: ReasonSignInAgain}, "sign in again to delete the account")
)

// Deletion is where the deletion of an account stands. The zero one was
// not asked for.
type Deletion struct {
	RequestedAt time.Time
	// DueAt is when the account is erased: DeletionWait after the request,
	// as the wait was then.
	DueAt time.Time
	// StartedAt is when erasing began, from where nothing takes it back.
	StartedAt time.Time
}

// Requested reports whether the deletion was asked for.
func (d Deletion) Requested() bool { return !d.RequestedAt.IsZero() }

// Started reports whether erasing has begun.
func (d Deletion) Started() bool { return !d.StartedAt.IsZero() }

// Due reports whether the account is to be erased at now.
func (d Deletion) Due(now time.Time) bool { return d.Requested() && !now.Before(d.DueAt) }
