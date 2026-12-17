package app

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// PersonalStore is what a person's own installations and instances are
// written and read through (ADR-0250).
type PersonalStore interface {
	// EnsurePersonalDefaultInstance writes the person's installation of
	// the default cluster and its one instance where they do not exist,
	// and answers the instance. Two callers at once make one pair.
	EnsurePersonalDefaultInstance(ctx context.Context, user grn.GRN) (*Instance, error)
	// PersonalDefaultInstance answers the person's instance of the
	// default cluster, or ErrInstanceNotFound where they have none yet.
	PersonalDefaultInstance(ctx context.Context, user grn.GRN) (*Instance, error)
	// ListUserInstallations returns the person's installations, the
	// default cluster's and those of clusters they registered, ordered
	// by GRN.
	ListUserInstallations(ctx context.Context, user grn.GRN) ([]*Installation, error)
}
