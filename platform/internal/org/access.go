package org

import (
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// GroupGrant is a role a Group gives every member it holds, people and
// bots, on its Organization or a Project of it (ADR-0363).
type GroupGrant struct {
	Group grn.GRN
	// Resource is the Group's Organization or a Project of it.
	Resource grn.GRN
	// ResourceName is the Organization's or the Project's name, as the
	// store read it.
	ResourceName string
	Role         Role
	GrantedBy    grn.GRN
	GrantedAt    time.Time
}

// ParseGrantRole parses the role a Group may be given: admin or member.
// Owner is a person's alone.
func ParseGrantRole(s string) (Role, error) {
	switch r := Role(s); r {
	case RoleAdmin, RoleMember:
		return r, nil
	}
	return "", ErrGrantRole
}

// AccessSource is what a role a member holds comes through.
type AccessSource string

const (
	// AccessFromMembership is the member's own role in the
	// Organization.
	AccessFromMembership AccessSource = "membership"
	// AccessFromGroup is a Group the member is in, by a grant or by
	// the Group's own roles.
	AccessFromGroup AccessSource = "group"
	// AccessFromProject is a Project the member is in, by the
	// Project's own roles.
	AccessFromProject AccessSource = "project"
)

// AccessStanding is whether a member holds a role its source names.
type AccessStanding string

const (
	// AccessHeld is a role the member holds.
	AccessHeld AccessStanding = "held"
	// AccessOwnerNotInTeam is a Group's role a registered bot would
	// hold were its owner in the Group (ADR-0363 decision 6).
	AccessOwnerNotInTeam AccessStanding = "owner_not_in_team"
	// AccessOwnerNotInProject is a Project's role a registered bot
	// would hold were its owner in the Project (ADR-0363 decision 6).
	AccessOwnerNotInProject AccessStanding = "owner_not_in_project"
	// AccessSuspended is a role of a member who is suspended, or whose
	// registered bot's owner is: the member keeps it and holds none of
	// it until resumed (ADR-0366).
	AccessSuspended AccessStanding = "suspended"
)

// AccessEntry is one role a member holds, or is held back from, on the
// Organization, a Project or a Group, and the source it comes through.
type AccessEntry struct {
	Resource     grn.GRN
	ResourceName string
	Role         Role
	Source       AccessSource
	SourceGRN    grn.GRN
	SourceName   string
	Standing     AccessStanding
}
