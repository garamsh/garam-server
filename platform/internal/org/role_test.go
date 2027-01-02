package org_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

func TestParseRole_KnownRoles(t *testing.T) {
	for _, s := range []string{"owner", "admin", "member"} {
		r, err := org.ParseRole(s)
		require.NoError(t, err)
		assert.Equal(t, s, string(r))
	}
}

// TestParseRole_Unknown reads the name the vocabulary has against one
// it does not: the same call, differing only in the string, so what
// refuses is the name rather than a parse that refuses every name.
func TestParseRole_Unknown(t *testing.T) {
	r, err := org.ParseRole("member")
	require.NoError(t, err)
	require.Equal(t, "member", string(r))

	_, err = org.ParseRole("superuser")
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
}

// TestActionConstants_SpellTheirWireStrings pins the action vocabulary
// as text. An action string is what a stored policy document names and
// what `api/openapi.yaml` and `client/src/api.ts` spell out, so
// renaming one breaks a contract already published; every other
// assertion in this file compares a constant to itself and reports
// nothing when it moves. Each is also one IsAction answers for, so a
// constant left out of the vocabulary fails here.
func TestActionConstants_SpellTheirWireStrings(t *testing.T) {
	cases := []struct {
		constant string
		want     string
	}{
		{org.ActionOrgRead, "iam:org.read"},
		{org.ActionOrgUpdate, "iam:org.update"},
		{org.ActionOrgDelete, "iam:org.delete"},
		{org.ActionOrgMemberList, "iam:org.member-list"},
		{org.ActionOrgInvite, "iam:org.invite"},

		{org.ActionGroupCreate, "iam:group.create"},
		{org.ActionGroupRead, "iam:group.read"},
		{org.ActionGroupUpdate, "iam:group.update"},
		{org.ActionGroupDelete, "iam:group.delete"},
		{org.ActionGroupMemberList, "iam:group.member-list"},
		{org.ActionGroupMemberAdd, "iam:group.member-add"},
		{org.ActionGroupMemberRemove, "iam:group.member-remove"},

		{org.ActionProjectCreate, "iam:project.create"},
		{org.ActionProjectRead, "iam:project.read"},
		{org.ActionProjectUpdate, "iam:project.update"},
		{org.ActionProjectDelete, "iam:project.delete"},
		{org.ActionProjectMemberList, "iam:project.member-list"},
		{org.ActionProjectMemberAdd, "iam:project.member-add"},
		{org.ActionProjectMemberRemove, "iam:project.member-remove"},

		{org.ActionPolicyCreate, "iam:policy.create"},
		{org.ActionPolicyRead, "iam:policy.read"},
		{org.ActionPolicyUpdate, "iam:policy.update"},
		{org.ActionPolicyAttach, "iam:policy.attach"},
		{org.ActionPolicyDetach, "iam:policy.detach"},
		{org.ActionPolicyDelete, "iam:policy.delete"},
		{org.ActionAuditRead, "iam:audit.read"},

		{org.ActionOperatorRead, "iam:operator.read"},
		{org.ActionOperatorRegister, "iam:operator.register"},
		{org.ActionOperatorUpdate, "iam:operator.update"},
		{org.ActionOperatorDelete, "iam:operator.delete"},
		{org.ActionOperatorReissue, "iam:operator.reissue"},
		{org.ActionOperatorDelegate, "iam:operator.delegate"},

		{org.ActionAppRead, "iam:app.read"},
		{org.ActionAppCreate, "iam:app.create"},
		{org.ActionAppUpdate, "iam:app.update"},
		{org.ActionAppDelete, "iam:app.delete"},
		{org.ActionInstallationCreate, "iam:installation.create"},
		{org.ActionInstallationRead, "iam:installation.read"},
		{org.ActionInstallationUpdate, "iam:installation.update"},
		{org.ActionInstallationDelete, "iam:installation.delete"},
		{org.ActionInstanceRead, "iam:instance.read"},
		{org.ActionInstanceRegister, "iam:instance.register"},
		{org.ActionInstanceUpdate, "iam:instance.update"},
		{org.ActionInstanceReissue, "iam:instance.reissue"},
		{org.ActionInstanceDelete, "iam:instance.delete"},
		{org.ActionBotPlace, "iam:bot.place"},
		{org.ActionBotRead, "iam:bot.read"},
		{org.ActionBotRegister, "iam:bot.register"},
		{org.ActionProductRead, "iam:product.read"},
		{org.ActionProductWork, "iam:product.work"},
		{org.ActionProductManage, "iam:product.manage"},
		{org.ActionProductOrder, "iam:product.order"},
		{org.ActionChatRead, "iam:chat.read"},
		{org.ActionChatPost, "iam:chat.post"},
		{org.ActionBotChat, "iam:bot.chat"},
		{org.ActionOrgEventRead, "iam:event.read"},
		{org.ActionOrgMailSend, "iam:mail.send"},
		{org.ActionPresenceRead, "iam:presence.read"},
		{org.ActionPresenceReport, "iam:presence.report"},
		{org.ActionWorkRead, "iam:work.read"},
		{org.ActionWorkGive, "iam:work.give"},
		{org.ActionWorkUpdate, "iam:work.update"},
		{org.ActionDocumentRead, "iam:document.read"},
		{org.ActionDocumentComment, "iam:document.comment"},
		{org.ActionDocumentWrite, "iam:document.write"},
		{org.ActionDocumentManage, "iam:document.manage"},
		{org.ActionDocumentErrand, "iam:document.errand"},
		{org.ActionTaskRead, "iam:task.read"},
		{org.ActionTaskWrite, "iam:task.write"},
		{org.ActionTaskErrand, "iam:task.errand"},

		{org.ActionBotRead, "iam:bot.read"},
		{org.ActionBotWatch, "iam:bot.watch"},
		{org.ActionBotPcHost, "iam:bot.pc-host"},
		{org.ActionBotRename, "iam:bot.rename"},
		{org.ActionBotCreate, "iam:bot.create"},
		{org.ActionBotConfigure, "iam:bot.configure"},
		{org.ActionBotRecover, "iam:bot.recover"},
		{org.ActionBotReplace, "iam:bot.replace"},
		{org.ActionEmailDomainManage, "iam:email-domain.manage"},
		{org.ActionEmailSend, "iam:email.send"},
		{org.ActionEmailRead, "iam:email.read"},

		{org.ActionBotTemplateRead, "iam:bot-template.read"},
		{org.ActionBotTemplatePublish, "iam:bot-template.publish"},
		{org.ActionExecutionProfileRead, "iam:execution-profile.read"},
		{org.ActionBotExecutionRead, "iam:bot.execution-read"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			assert.Equal(t, c.want, c.constant)
			assert.True(t, org.IsAction(c.constant))
		})
	}
}

// TestIsAction_RefusesWhatOnlyAWildcardMatches holds that a name a
// role's wildcard covers is not thereby an action. The defined action
// with the same prefix is the control.
func TestIsAction_RefusesWhatOnlyAWildcardMatches(t *testing.T) {
	assert.True(t, org.IsAction(org.ActionOrgDelete))
	for _, name := range []string{"iam:org.*", "iam:org.frobnicate", ""} {
		assert.False(t, org.IsAction(name), name)
	}
}

func TestRoleActions_GrantSets(t *testing.T) {
	assert.Equal(t,
		[]string{
			"iam:org.*", "iam:group.*", "iam:project.*", "iam:policy.*",
			org.ActionAuditRead, org.ActionPermitWrite, org.ActionInstallationCreate,
			org.ActionInstallationUpdate, org.ActionCodehubOrgDelete,
			org.ActionConnectionManage, org.ActionTrustPolicyManage, org.ActionPluginManage, org.ActionOperatorRead, org.ActionOperatorRegister, org.ActionOperatorUpdate,
			org.ActionOperatorDelete, org.ActionOperatorReissue, org.ActionOperatorDelegate,
			org.ActionAppRead, org.ActionAppCreate, org.ActionAppUpdate, org.ActionAppDelete,
			org.ActionInstallationRead, org.ActionInstallationDelete,
			org.ActionInstanceRead, org.ActionInstanceRegister, org.ActionInstanceUpdate,
			org.ActionInstanceReissue, org.ActionInstanceDelete, org.ActionBotPlace, org.ActionBotRead, org.ActionBotRegister, org.ActionProductRead, org.ActionProductWork, org.ActionProductManage, org.ActionProductOrder, org.ActionChatRead, org.ActionChatPost, org.ActionBotChat, org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate, org.ActionDocumentRead, org.ActionDocumentComment, org.ActionDocumentWrite, org.ActionDocumentManage, org.ActionDocumentErrand, org.ActionTaskRead, org.ActionTaskWrite, org.ActionTaskErrand, org.ActionOrgEventRead, org.ActionOrgMailSend,
			org.ActionBotRename, org.ActionBotCreate,
			org.ActionBotConfigure, org.ActionBotRecover, org.ActionBotTemplateRead,
			org.ActionBotTemplatePublish,
			org.ActionExecutionProfileRead, org.ActionBotExecutionRead,
			org.ActionBotReplace,
			org.ActionEmailDomainManage, org.ActionEmailSend, org.ActionEmailRead,
			org.ActionCodehubRepoRead, org.ActionCodehubOrgUse, org.ActionCodehubRepoWrite,
			org.ActionCodehubRepoCreate, org.ActionCodehubRunnerAdminister,
			org.ActionCodehubRepoRun, org.ActionCodehubRepoDelete,
			org.ActionCodehubRepoRelease,
			org.ActionCodehubRepoPropose,
			org.ActionCodehubRepoImagePull,
			org.ActionCodehubRepoImagePush,
			org.ActionCodehubRepoSecrets,
		},
		org.RoleOwner.Actions())
	assert.Equal(t,
		[]string{
			org.ActionOrgRead, org.ActionOrgUpdate, org.ActionOrgMemberList, org.ActionOrgInvite,
			org.ActionOrgEdit, org.ActionOrgInvitationManage, org.ActionOrgMemberRole,
			org.ActionOrgMemberSuspend, org.ActionOrgMemberRemove,
			org.ActionConnectionManage, org.ActionTrustPolicyManage, org.ActionPluginManage,
			"iam:group.*", "iam:project.*", "iam:policy.*",
			org.ActionAuditRead,
			org.ActionOperatorRead, org.ActionOperatorRegister, org.ActionOperatorUpdate,
			org.ActionOperatorDelete, org.ActionOperatorReissue, org.ActionOperatorDelegate,
			org.ActionAppRead, org.ActionAppCreate, org.ActionAppUpdate, org.ActionAppDelete,
			org.ActionInstallationRead, org.ActionInstallationDelete,
			org.ActionInstanceRead, org.ActionInstanceRegister, org.ActionInstanceUpdate,
			org.ActionInstanceReissue, org.ActionInstanceDelete, org.ActionBotPlace, org.ActionBotRead, org.ActionBotRegister, org.ActionProductRead, org.ActionProductWork, org.ActionProductManage, org.ActionProductOrder, org.ActionChatRead, org.ActionChatPost, org.ActionBotChat, org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate, org.ActionDocumentRead, org.ActionDocumentComment, org.ActionDocumentWrite, org.ActionDocumentManage, org.ActionDocumentErrand, org.ActionTaskRead, org.ActionTaskWrite, org.ActionTaskErrand, org.ActionOrgEventRead, org.ActionOrgMailSend,
			org.ActionBotRename, org.ActionBotCreate,
			org.ActionBotConfigure, org.ActionBotRecover, org.ActionBotTemplateRead,
			org.ActionBotTemplatePublish,
			org.ActionExecutionProfileRead, org.ActionBotExecutionRead,
			org.ActionBotReplace,
			org.ActionEmailDomainManage, org.ActionEmailSend, org.ActionEmailRead,
			org.ActionCodehubRepoRead, org.ActionCodehubOrgUse, org.ActionCodehubRepoWrite,
			org.ActionCodehubRepoCreate, org.ActionCodehubRunnerAdminister,
			org.ActionCodehubRepoRun, org.ActionCodehubRepoDelete,
			org.ActionCodehubRepoRelease,
			org.ActionCodehubRepoPropose,
			org.ActionCodehubRepoImagePull,
			org.ActionCodehubRepoImagePush,
			org.ActionCodehubRepoSecrets,
		},
		org.RoleAdmin.Actions())
	assert.Equal(t,
		[]string{
			org.ActionOrgRead, org.ActionOrgMemberList,
			org.ActionGroupRead, org.ActionGroupMemberList,
			org.ActionProjectRead, org.ActionProjectMemberList,
			org.ActionOperatorRead, org.ActionAppRead, org.ActionInstallationRead, org.ActionInstanceRead,
			org.ActionBotRead, org.ActionProductRead, org.ActionProductWork,
			org.ActionChatRead, org.ActionChatPost, org.ActionBotChat, org.ActionPresenceRead, org.ActionPresenceReport,
			org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate, org.ActionDocumentRead, org.ActionDocumentErrand, org.ActionTaskRead, org.ActionTaskWrite, org.ActionTaskErrand,
			org.ActionBotRename, org.ActionBotCreate, org.ActionBotTemplateRead,
			org.ActionExecutionProfileRead, org.ActionEmailSend, org.ActionEmailRead,
			org.ActionCodehubRepoRead, org.ActionCodehubOrgUse,
			org.ActionCodehubRepoImagePull,
		},
		org.RoleMember.Actions())
	assert.Empty(t, org.Role("").Actions())
}

// TestRoleActions_NoRoleReachesBotWatch pins what the grant sets
// above leave implicit: no role names `iam:bot.watch` or
// `iam:bot.pc-host` (ADR-0351), and none
// carries the `iam:bot.*` that would reach it without naming it.
// ADR-0022 separates watching from reading so an organization may give
// one and withhold the other, and ADR-0012 keeps provisioning out of a
// wildcard; both make a bot action a role grants a deliberate one.
//
// The read and the rename are the control. Without them the two
// refusals hold for a role that grants nothing at all, which is a
// different state and the one most likely to arrive by accident.
func TestRoleActions_NoRoleReachesBotWatch(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.NotContains(t, r.Actions(), org.ActionBotWatch, string(r))
		assert.NotContains(t, r.Actions(), org.ActionBotPcHost, string(r))
		assert.NotContains(t, r.Actions(), "iam:bot.*", string(r))
		assert.Contains(t, r.Actions(), org.ActionBotRead, string(r))
		assert.Contains(t, r.Actions(), org.ActionBotRename, string(r))
	}
}

// TestRoleActions_NoRoleDefinesABot pins ADR-0090: garam accepts no
// desired value, so no role grants the `iam:bot.define` a definition
// was written under. Creating through the control service is the
// control: every role still reaches a bot's creation.
func TestRoleActions_NoRoleDefinesABot(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.NotContains(t, r.Actions(), "iam:bot.define", string(r))
		assert.Contains(t, r.Actions(), org.ActionBotCreate, string(r))
	}
}

// TestRoleActions_OnlyOwnerAndAdminRegisterAnOperator pins the split
// ADR-0045 rests on: every role reads the operators an org registered,
// because defining a bot needed the list to name one from, and only
// the two administrative roles register one. Deleting one goes with
// registering it and is named separately, because it is the action
// that stops an operator rather than records one (ADR-0070), and so is
// changing what the org calls one (ADR-0074). The read is the control
// — without it the member's refusals would also hold for a role that
// reaches no operator action at all.
func TestRoleActions_OnlyOwnerAndAdminRegisterAnOperator(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.Contains(t, r.Actions(), org.ActionOperatorRead, string(r))
		assert.NotContains(t, r.Actions(), "iam:operator.*", string(r))
	}
	for _, action := range []string{org.ActionOperatorRegister, org.ActionOperatorUpdate, org.ActionOperatorDelete, org.ActionOperatorReissue} {
		assert.Contains(t, org.RoleOwner.Actions(), action)
		assert.Contains(t, org.RoleAdmin.Actions(), action)
		assert.NotContains(t, org.RoleMember.Actions(), action)
	}
}

// TestRoleActions_OnlyTheOwnerInstallsAndOnlyOwnerAndAdminStandAnInstanceUp
// pins ADR-0192 decisions 4 and 9: every role reads the apps, the
// installations and the instances of an org; installing writes permits,
// so the owner alone installs, as the owner alone writes a permit; the
// two administrative roles uninstall, create, change, re-register or
// delete an instance, or place a declaration on it (ADR-0187); each is
// named and none is granted by a wildcard. The reads are the control
// for the member's refusals, and the owner's install for the
// administrator's.
func TestRoleActions_OnlyTheOwnerInstallsAndOnlyOwnerAndAdminStandAnInstanceUp(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		for _, read := range []string{org.ActionAppRead, org.ActionInstallationRead, org.ActionInstanceRead} {
			assert.Contains(t, r.Actions(), read, string(r))
		}
		for _, wildcard := range []string{"iam:app.*", "iam:installation.*", "iam:instance.*"} {
			assert.NotContains(t, r.Actions(), wildcard, string(r))
		}
	}
	assert.Contains(t, org.RoleOwner.Actions(), org.ActionInstallationCreate)
	assert.NotContains(t, org.RoleAdmin.Actions(), org.ActionInstallationCreate)
	assert.NotContains(t, org.RoleMember.Actions(), org.ActionInstallationCreate)
	for _, action := range []string{org.ActionInstallationDelete, org.ActionInstanceRegister, org.ActionInstanceUpdate,
		org.ActionInstanceReissue, org.ActionInstanceDelete, org.ActionBotPlace} {
		assert.Contains(t, org.RoleOwner.Actions(), action)
		assert.Contains(t, org.RoleAdmin.Actions(), action)
		assert.NotContains(t, org.RoleMember.Actions(), action)
	}
}

// TestRoleActions_OnlyOwnerAndAdminConfigureOrDelegate pins ADR-0078's
// split: every role may ask a delegated operator to create a bot
// from an allowed profile, and only the two administrative roles may
// change execution settings or delegate to an operator. Creating is the
// control: without it the member's refusals would also hold for a role
// that reaches no execution action at all.
func TestRoleActions_OnlyOwnerAndAdminConfigureOrDelegate(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.Contains(t, r.Actions(), org.ActionBotCreate, string(r))
	}
	for _, action := range []string{org.ActionBotConfigure, org.ActionOperatorDelegate} {
		assert.Contains(t, org.RoleOwner.Actions(), action)
		assert.Contains(t, org.RoleAdmin.Actions(), action)
		assert.NotContains(t, org.RoleMember.Actions(), action)
	}
}

// TestRoleActions_OnlyOwnerAndAdminPublishOrReadExecution pins the
// #1170 matrix: every role reads the Operator's published templates and
// profiles it creates a bot from, and only the two administrative
// roles publish a template or read a bot's execution. The two reads
// are the control: without them the member's refusals would also hold
// for a role that reaches no Operator action at all.
func TestRoleActions_OnlyOwnerAndAdminPublishOrReadExecution(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.Contains(t, r.Actions(), org.ActionBotTemplateRead, string(r))
		assert.Contains(t, r.Actions(), org.ActionExecutionProfileRead, string(r))
	}
	for _, action := range []string{org.ActionBotTemplatePublish, org.ActionBotExecutionRead} {
		assert.Contains(t, org.RoleOwner.Actions(), action)
		assert.Contains(t, org.RoleAdmin.Actions(), action)
		assert.NotContains(t, org.RoleMember.Actions(), action)
	}
}

func TestActionsFor_UnionsKnownRoles(t *testing.T) {
	assert.Equal(t,
		[]string{
			org.ActionOrgRead, org.ActionOrgMemberList,
			org.ActionGroupRead, org.ActionGroupMemberList,
			org.ActionProjectRead, org.ActionProjectMemberList,
			org.ActionOperatorRead, org.ActionAppRead, org.ActionInstallationRead, org.ActionInstanceRead,
			org.ActionBotRead, org.ActionProductRead, org.ActionProductWork,
			org.ActionChatRead, org.ActionChatPost, org.ActionBotChat, org.ActionPresenceRead, org.ActionPresenceReport,
			org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate, org.ActionDocumentRead, org.ActionDocumentErrand, org.ActionTaskRead, org.ActionTaskWrite, org.ActionTaskErrand,
			org.ActionBotRename, org.ActionBotCreate, org.ActionBotTemplateRead,
			org.ActionExecutionProfileRead, org.ActionEmailSend, org.ActionEmailRead,
			org.ActionCodehubRepoRead, org.ActionCodehubOrgUse,
			org.ActionCodehubRepoImagePull,
			org.ActionOrgUpdate, org.ActionOrgInvite,
			org.ActionOrgEdit, org.ActionOrgInvitationManage, org.ActionOrgMemberRole,
			org.ActionOrgMemberSuspend, org.ActionOrgMemberRemove,
			org.ActionConnectionManage, org.ActionTrustPolicyManage, org.ActionPluginManage,
			"iam:group.*", "iam:project.*", "iam:policy.*",
			org.ActionAuditRead,
			org.ActionOperatorRegister, org.ActionOperatorUpdate, org.ActionOperatorDelete,
			org.ActionOperatorReissue, org.ActionOperatorDelegate,
			org.ActionAppCreate, org.ActionAppUpdate, org.ActionAppDelete,
			org.ActionInstallationDelete, org.ActionInstanceRegister, org.ActionInstanceUpdate,
			org.ActionInstanceReissue, org.ActionInstanceDelete, org.ActionBotPlace, org.ActionBotRegister, org.ActionProductManage, org.ActionProductOrder, org.ActionDocumentComment, org.ActionDocumentWrite, org.ActionDocumentManage, org.ActionOrgEventRead, org.ActionOrgMailSend, org.ActionBotConfigure, org.ActionBotRecover,
			org.ActionBotTemplatePublish, org.ActionBotExecutionRead,
			org.ActionBotReplace,
			org.ActionEmailDomainManage,
			org.ActionCodehubRepoWrite, org.ActionCodehubRepoCreate, org.ActionCodehubRunnerAdminister,
			org.ActionCodehubRepoRun, org.ActionCodehubRepoDelete,
			org.ActionCodehubRepoRelease,
			org.ActionCodehubRepoPropose,
			org.ActionCodehubRepoImagePush,
			org.ActionCodehubRepoSecrets,
		},
		org.ActionsFor([]string{"member", "admin"}))
	assert.Empty(t, org.ActionsFor([]string{"superuser"}))
	assert.Empty(t, org.ActionsFor(nil))
}

// TestRoleActions_AMemberReadsRepositoriesAndOnlyOwnersAndAdminsWrite
// pins ADR-0149 item 1: every role reads and uses codehub, and an
// owner's `permit` says who else writes. Each is named rather than
// granted as `codehub:*`.
func TestRoleActions_AMemberReadsRepositoriesAndOnlyOwnersAndAdminsWrite(t *testing.T) {
	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.Contains(t, r.Actions(), org.ActionCodehubRepoRead, string(r))
		assert.Contains(t, r.Actions(), org.ActionCodehubOrgUse, string(r))
		assert.Contains(t, r.Actions(), org.ActionCodehubRepoImagePull, string(r))
		assert.NotContains(t, r.Actions(), "codehub:*", string(r))
	}
	for _, action := range []string{
		org.ActionCodehubRepoWrite, org.ActionCodehubRepoCreate, org.ActionCodehubRunnerAdminister,
		org.ActionCodehubRepoRun, org.ActionCodehubRepoDelete,
		org.ActionCodehubRepoRelease,
		org.ActionCodehubRepoPropose,
		org.ActionCodehubRepoImagePush,
		org.ActionCodehubRepoSecrets,
	} {
		assert.Contains(t, org.RoleOwner.Actions(), action)
		assert.Contains(t, org.RoleAdmin.Actions(), action)
		assert.NotContains(t, org.RoleMember.Actions(), action)
	}
}

// TestRoleActions_OnlyAnOwnerDeletesACodehubOrganization pins
// ADR-0206. The owner is the control for the two refusals.
func TestRoleActions_OnlyAnOwnerDeletesACodehubOrganization(t *testing.T) {
	assert.Contains(t, org.RoleOwner.Actions(), org.ActionCodehubOrgDelete)
	assert.NotContains(t, org.RoleAdmin.Actions(), org.ActionCodehubOrgDelete)
	assert.NotContains(t, org.RoleMember.Actions(), org.ActionCodehubOrgDelete)
}

// TestIsAction_NamesNoCodehubAction holds that codehub's actions are
// granted by the roles and asked of the policy service, not checked
// by an operation of this platform. An iam action beside them is the
// control.
func TestIsAction_NamesNoCodehubAction(t *testing.T) {
	assert.True(t, org.IsAction(org.ActionOrgRead))
	for _, action := range []string{
		org.ActionCodehubRepoRead, org.ActionCodehubRepoWrite, org.ActionCodehubRepoCreate,
		org.ActionCodehubRepoRun, org.ActionCodehubRepoDelete, org.ActionCodehubOrgDelete,
		org.ActionCodehubRepoRelease,
		org.ActionCodehubRepoPropose,
		org.ActionCodehubRepoImagePull,
		org.ActionCodehubRepoImagePush,
		org.ActionCodehubRepoSecrets,
		org.ActionCodehubRunnerAdminister, org.ActionCodehubOrgUse,
	} {
		assert.False(t, org.IsAction(action), action)
	}
}
