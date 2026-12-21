package audit

import (
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// RecordedSend is a send event as stored, read back for the
// organization it names (ADR-0201). A refused send has no message.
type RecordedSend struct {
	Send
	ID         int64
	RecordedAt time.Time
}

// ReconstructSend rebuilds a stored send event. It is the read side's
// only way to one, and it refuses a row the write side could not have
// produced.
func ReconstructSend(sender, recipient grn.GRN, decision Decision, messageID string,
	stored, recordedAt time.Time) (RecordedSend, error) {
	switch {
	case decision == DecisionAuthorized && messageID != "":
		return RecordedSend{Send: Authorized(sender, recipient, messageID, stored), RecordedAt: recordedAt}, nil
	case decision == DecisionRefused && messageID == "":
		return RecordedSend{Send: Refused(sender, recipient), RecordedAt: recordedAt}, nil
	}
	return RecordedSend{}, errorx.New(errorx.KindInternal, "audit: stored send event is neither authorized with a message nor refused without")
}

// Change is what garam changed about who belongs to an organization
// (ADR-0201).
type Change string

const (
	// ChangeOrgCreated is the organization's creation.
	ChangeOrgCreated Change = "org_created"
	// ChangeMemberAdded is a member joining.
	ChangeMemberAdded Change = "member_added"
	// ChangeMemberRemoved is a member leaving or being removed.
	ChangeMemberRemoved Change = "member_removed"
	// ChangeMemberRoleChanged is a member's role changing.
	ChangeMemberRoleChanged Change = "member_role_changed"
	// ChangeMemberSuspended is a member's access being set aside; the
	// role is the one they keep (ADR-0366).
	ChangeMemberSuspended Change = "member_suspended"
	// ChangeMemberResumed is a suspended member's access being given back.
	ChangeMemberResumed Change = "member_resumed"
)

// RecordedChange is one change event as stored. RoleBefore is empty
// where the member held no role before, RoleAfter where it holds none
// after, and both for the organization's creation.
type RecordedChange struct {
	ID         int64
	Subject    grn.GRN
	Change     Change
	RoleBefore string
	RoleAfter  string
	RecordedAt time.Time
}

// ReconstructChange rebuilds a stored change event, refusing a change
// the write side does not name.
func ReconstructChange(subject grn.GRN, change Change, before, after string, recordedAt time.Time) (RecordedChange, error) {
	switch change {
	case ChangeOrgCreated, ChangeMemberAdded, ChangeMemberRemoved, ChangeMemberRoleChanged,
		ChangeMemberSuspended, ChangeMemberResumed:
		return RecordedChange{Subject: subject, Change: change, RoleBefore: before, RoleAfter: after, RecordedAt: recordedAt}, nil
	}
	return RecordedChange{}, errorx.New(errorx.KindInternal, "audit: unknown change "+string(change))
}
