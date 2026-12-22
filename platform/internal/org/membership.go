package org

import (
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Membership ties a user to an Organization with a Role. Every field
// is one the store writes and reads back, and the aggregate holds no
// invariant over any of them, so they are exported and whatever
// restores a row does it from outside this package (ADR-0069).
type Membership struct {
	Organization grn.GRN
	User         grn.GRN
	Role         Role
	CreatedAt    time.Time
	// SuspendedAt is when the member was suspended, nil while they are
	// not (ADR-0366).
	SuspendedAt *time.Time
	// InvitedBy is who issued the invitation the member joined by, nil
	// for one who joined another way.
	InvitedBy *grn.GRN
}

// NewMembership constructs a Membership, stamping CreatedAt.
func NewMembership(orgGRN, userGRN grn.GRN, role Role) *Membership {
	return &Membership{Organization: orgGRN, User: userGRN, Role: role, CreatedAt: time.Now().UTC()}
}
