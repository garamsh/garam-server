package org

import "slices"

// divided maps each action ADR-0473 decision 18 divides to its parts.
// iam:group.update and iam:project.update are not in it: they kept
// their meaning, and the roles a group or project holds took their own.
var divided = map[string][]string{
	ActionOrgUpdate: {
		ActionOrgEdit, ActionConnectionManage, ActionTrustPolicyManage, ActionPluginManage,
	},
	ActionOrgInvite: {
		ActionOrgInvitationManage, ActionOrgMemberRole, ActionOrgMemberSuspend, ActionOrgMemberRemove,
	},
	ActionPolicyAttach: {ActionPolicyLink, ActionGroupGrant},
}

// Parts returns what a divided action is divided into, and nil for any
// other.
func Parts(action string) []string {
	return slices.Clone(divided[action])
}

// Holds reports whether a list of action names covers action: by naming
// it, or by naming the action it is a part of.
func Holds(names []string, action string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		return name == action || slices.Contains(divided[name], action)
	})
}
