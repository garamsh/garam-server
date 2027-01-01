package org_test

import (
	"testing"

	"github.com/garamsh/garam-server/platform/internal/org"
)

func TestHolds_OldNameCoversItsPartsOnly(t *testing.T) {
	cases := []struct {
		names  []string
		action string
		want   bool
	}{
		{[]string{org.ActionOrgUpdate}, org.ActionPluginManage, true},
		{[]string{org.ActionOrgInvite}, org.ActionOrgMemberRemove, true},
		{[]string{org.ActionPolicyAttach}, org.ActionGroupGrant, true},
		{[]string{org.ActionOrgEdit}, org.ActionOrgUpdate, false},
		{[]string{org.ActionOrgEdit}, org.ActionPluginManage, false},
		{[]string{org.ActionOrgInvite}, org.ActionOrgEdit, false},
		{[]string{org.ActionGroupUpdate}, org.ActionGroupGrant, false},
		{[]string{org.ActionProjectUpdate}, org.ActionProjectGrant, false},
		{nil, org.ActionOrgEdit, false},
	}
	for _, c := range cases {
		if got := org.Holds(c.names, c.action); got != c.want {
			t.Errorf("Holds(%v, %s) = %v, want %v", c.names, c.action, got, c.want)
		}
	}
}
