package org

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// InvitationID names an Invitation to the organization that issued it.
// Unlike the token it admits no one, so it can be listed (ADR-0136).
type InvitationID uuid.UUID

func (id InvitationID) String() string { return uuid.UUID(id).String() }

// Invitation is a one-time bearer token that admits a user into an
// Organization with a fixed Role. Orgs grow by invitation and
// acceptance, not open signup. Every field is one the store writes and
// reads back, and the aggregate holds no invariant over any of them, so
// they are exported and whatever restores a row does it from outside
// this package (ADR-0069).
type Invitation struct {
	ID InvitationID
	// Token is the bearer value itself, which the store keeps only the
	// hash of (ADR-0439): an invitation read by its token carries it,
	// and a listed one carries none.
	Token        string
	Organization grn.GRN
	Role         Role
	CreatedBy    grn.GRN
	CreatedAt    time.Time
	ExpiresAt    time.Time
	AcceptedBy   grn.GRN
	AcceptedAt   time.Time
	// Email is the Hash of the address the invitation was mailed to,
	// nil for one handed over as a link. Accepting one binds the
	// address to the account that accepts, and one mailed to an
	// address bound to another account admits nobody else (ADR-0359).
	Email *mail.Hash
}

// NewInvitationToken returns a random invitation token. The token is a
// 192-bit secret rendered as hex so it also satisfies the GRN
// identifier alphabet.
func NewInvitationToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "invitation token")
	}
	return hex.EncodeToString(b[:]), nil
}

// NewInvitation constructs a pending Invitation, stamping CreatedAt.
func NewInvitation(token string, orgGRN grn.GRN, role Role, createdBy grn.GRN, expiresAt time.Time) *Invitation {
	return &Invitation{
		ID:           InvitationID(uuid.New()),
		Token:        token,
		Organization: orgGRN,
		Role:         role,
		CreatedBy:    createdBy,
		CreatedAt:    time.Now().UTC(),
		ExpiresAt:    expiresAt.UTC(),
	}
}

// Accepted reports whether the invitation has been used.
func (i *Invitation) Accepted() bool { return !i.AcceptedAt.IsZero() }

// Expired reports whether the invitation is past its expiry at now.
func (i *Invitation) Expired(now time.Time) bool { return !now.Before(i.ExpiresAt) }
