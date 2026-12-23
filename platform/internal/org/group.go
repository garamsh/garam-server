package org

import (
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Group is a member container that belongs to a single Organization.
// Every field is one the store writes and reads back, and the aggregate
// holds no invariant over any of them, so they are exported and
// whatever restores a row does it from outside this package (ADR-0069).
type Group struct {
	GRN          grn.GRN
	Name         string
	Organization grn.GRN
	// Parent is the Group this one stands directly under, zero at the
	// top. It gives nothing to this one or to its members (ADR-0394
	// decision 17).
	Parent    grn.GRN
	Roles     []string
	Policies  []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewGroup constructs a Group tied to the given Organization GRN. The
// optional roles are the ones the Group grants its members. CreatedAt
// and UpdatedAt are stamped from one instant.
func NewGroup(g grn.GRN, name string, orgGRN grn.GRN, roles ...string) *Group {
	now := time.Now().UTC()
	return &Group{GRN: g, Name: name, Organization: orgGRN, Roles: roles, CreatedAt: now, UpdatedAt: now}
}

// MaxGroupLevels is how many Groups stand under one another at most, the
// one at the top counted.
const MaxGroupLevels = 5

// GroupPlace is what decides whether a Group may stand under a parent.
type GroupPlace struct {
	// ParentLevel is the level the parent stands at, 1 at the top, and 0
	// where the Organization has no such Group.
	ParentLevel int
	// Height is how many levels the Group and what hangs under it take,
	// 0 for one that is not made yet.
	Height int
	// ParentBeneath says the parent is the Group itself or beneath it.
	ParentBeneath bool
}

// Check refuses a place that is not in the Organization, closes a circle
// or stands a Group deeper than MaxGroupLevels.
func (p GroupPlace) Check() error {
	switch {
	case p.ParentLevel == 0:
		return ErrGroupParentNotFound
	case p.ParentBeneath:
		return ErrGroupParentBeneath
	case p.ParentLevel+max(p.Height, 1) > MaxGroupLevels:
		return ErrGroupTooDeep
	}
	return nil
}

// GroupRef names a Group another one is placed by.
type GroupRef struct {
	GRN  grn.GRN
	Name string
}

// NearGroups are the Groups around one: Above is the one it stands under,
// nil at the top, Beneath those directly under it, and Beside those under
// the same one, which at the top is every other at the top.
type NearGroups struct {
	Above   *GroupRef
	Beneath []GroupRef
	Beside  []GroupRef
}

// GroupFace is what a Group tells those who would write to it.
type GroupFace struct {
	// About is its introduction, empty where nobody wrote one.
	About string
	// Contact is nil where the Group names nobody.
	Contact *GroupContact
}

// GroupContact is who a Group names to receive its mail.
type GroupContact struct {
	// ID is their address, a member's bot's its seat's.
	ID string
	// Name is empty where there is none to show.
	Name string
	// Receives says they can receive now (ADR-0394 decision 8).
	Receives bool
}
