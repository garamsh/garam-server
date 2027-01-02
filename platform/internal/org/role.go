package org

import (
	"slices"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/errorx"
)

// Role is the org-level permission carried by a Membership. Roles are
// ordered: owner > admin > member.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// ParseRole parses a Role from its string form.
func ParseRole(s string) (Role, error) {
	switch r := Role(s); r {
	case RoleOwner, RoleAdmin, RoleMember:
		return r, nil
	}
	return "", errorx.New(errorx.KindInvalidArgument, "org: unknown role")
}

// Org-scoped action constants. Domains own their actions (ADR-0003);
// the policy service matches the strings only.
const (
	ActionOrgRead       = "iam:org.read"
	ActionOrgUpdate     = "iam:org.update"
	ActionOrgDelete     = "iam:org.delete"
	ActionOrgMemberList = "iam:org.member-list"
	ActionOrgInvite     = "iam:org.invite"

	// The parts iam:org.update and iam:org.invite divide into (ADR-0473
	// decision 18). The old names stay: a rule or a scope naming one
	// covers its parts (Holds).
	ActionOrgEdit             = "iam:org.edit"
	ActionOrgInvitationManage = "iam:org.invitation-manage"
	ActionOrgMemberRole       = "iam:org.member-role"
	ActionOrgMemberSuspend    = "iam:org.member-suspend"
	ActionOrgMemberRemove     = "iam:org.member-remove"
	ActionConnectionManage    = "iam:connection.manage"
	ActionTrustPolicyManage   = "iam:trust-policy.manage"
	ActionPluginManage        = "iam:plugin.manage"
	// ActionGroupGrant and ActionProjectGrant gate the roles a group or
	// a project holds, and ActionPolicyLink puts a policy on a
	// principal.
	ActionGroupGrant   = "iam:group.grant"
	ActionProjectGrant = "iam:project.grant"
	ActionPolicyLink   = "iam:policy.link"

	// ActionOwnerManage names the action that gates granting or taking
	// ownership (ADR-0241). It reuses the one an owner alone holds, so
	// no role list changes: whoever may delete the organization may
	// grant or take ownership.
	ActionOwnerManage = ActionOrgDelete

	ActionGroupCreate       = "iam:group.create"
	ActionGroupRead         = "iam:group.read"
	ActionGroupUpdate       = "iam:group.update"
	ActionGroupDelete       = "iam:group.delete"
	ActionGroupMemberList   = "iam:group.member-list"
	ActionGroupMemberAdd    = "iam:group.member-add"
	ActionGroupMemberRemove = "iam:group.member-remove"

	ActionProjectCreate       = "iam:project.create"
	ActionProjectRead         = "iam:project.read"
	ActionProjectUpdate       = "iam:project.update"
	ActionProjectDelete       = "iam:project.delete"
	ActionProjectMemberList   = "iam:project.member-list"
	ActionProjectMemberAdd    = "iam:project.member-add"
	ActionProjectMemberRemove = "iam:project.member-remove"

	// Policy management actions. The org owns them because policies
	// are org-managed data and the api server may not import the
	// engine that stores them (ADR-0003).
	ActionPolicyCreate = "iam:policy.create"
	ActionPolicyRead   = "iam:policy.read"
	ActionPolicyUpdate = "iam:policy.update"
	ActionPolicyAttach = "iam:policy.attach"
	ActionPolicyDetach = "iam:policy.detach"
	ActionPolicyDelete = "iam:policy.delete"

	// ActionAuditRead is reading what an organization's audit holds: the
	// policy service's policy writes and denials (ADR-0148) and the
	// platform's send and change events (ADR-0201). The policy service
	// decides it. Owners and admins hold it one at a time: it shares no
	// prefix with `iam:policy.*`.
	ActionAuditRead = "iam:audit.read"

	// ActionPermitWrite is writing a permit of the organization's
	// delegated authority (ADR-0145 item 4). The owner alone holds it,
	// here as in the policy service's schema, and checkPermissions asks
	// the service (ADR-0172).
	ActionPermitWrite = "iam:permit.write"

	// Reading the operators an org has registered, and registering one
	// (ADR-0045). The org owns the constants for the reason it owns the
	// policy ones, and internal/operator does not import this package.
	ActionOperatorRead = "iam:operator.read"
	// ActionOperatorRegister is recording that the org has an operator.
	// It mints no certificate: what the record admits, it admits for a
	// certificate the org's authority signed and this action does not
	// sign (ADR-0070).
	ActionOperatorRegister = "iam:operator.register"
	// ActionOperatorDelete is withdrawing that record, which stops the
	// operator authenticating (ADR-0070). It is an action of its own
	// rather than the registering one, because it is the first thing a
	// member does here that takes a machine identity away: registering
	// grants nothing and this withdraws what an operator runs on.
	ActionOperatorDelete = "iam:operator.delete"
	// ActionOperatorReissue is issuing an operator a key beside or in
	// place of the one it holds, and withdrawing one, which voids every
	// token exchanged under it (ADR-0102). It is an action of its own
	// for the reason deleting is: it withdraws what an operator runs on
	// until the new key is placed, which registering does not.
	ActionOperatorReissue = "iam:operator.reissue"
	// ActionOperatorUpdate is changing what the org says about an
	// operator: its name and description (ADR-0074). It is an action of
	// its own because it neither grants what registering does nor
	// withdraws what deleting does.
	ActionOperatorUpdate = "iam:operator.update"
	// ActionOperatorDelegate is granting a hosted operator bounded
	// authority over the org's controllers, and withdrawing it
	// (ADR-0078). It is the administrative act of handing execution to
	// a service, which registering an operator alone does not do.
	ActionOperatorDelegate = "iam:operator.delegate"

	// The app system (ADR-0192 decision 9): reading the apps an org may
	// install, installing one, which writes the app's requested actions
	// as permits and so is the owner's as ActionPermitWrite is, reading
	// and uninstalling an installation, and creating, reading,
	// describing, re-registering and deleting an instance of one. They
	// are named one at a time, and the org owns them for the reason it
	// owns the operator's.
	ActionAppRead            = "iam:app.read"
	ActionAppCreate          = "iam:app.create"
	ActionAppUpdate          = "iam:app.update"
	ActionAppDelete          = "iam:app.delete"
	ActionInstallationCreate = "iam:installation.create"
	ActionInstallationRead   = "iam:installation.read"
	ActionInstallationDelete = "iam:installation.delete"
	// ActionInstallationUpdate changes what an installation is granted
	// beyond its requested actions, today bot hosting, so it writes a
	// permit and is the owner's as ActionInstallationCreate is.
	ActionInstallationUpdate = "iam:installation.update"
	ActionInstanceRead       = "iam:instance.read"
	ActionInstanceRegister   = "iam:instance.register"
	ActionInstanceUpdate     = "iam:instance.update"
	ActionInstanceReissue    = "iam:instance.reissue"
	ActionInstanceDelete     = "iam:instance.delete"
	// Placing, changing and tombstoning a declaration on an instance,
	// what its connector applies (ADR-0187), decided on the instance
	// (ADR-0192 decision 10). Reading what is placed is
	// ActionInstanceRead.
	ActionBotPlace = "iam:bot.place"
	// ActionBotRead is reading whether a bot can take a message
	// (ADR-0197), decided on the organization.
	ActionBotRead = "iam:bot.read"
	// ActionBotRegister is accepting or refusing a member's offer to
	// register a personal bot with the organization, inviting a member
	// to, and ending a registration (ADR-0251). Reading a registered bot
	// stays ActionBotRead. A registration hands over a SOUL and grants
	// nothing else, so membership alone does not grant it.
	ActionBotRegister = "iam:bot.register"

	// The organization's products (ADR-0266). Reading them, their board
	// and the orders they received is ActionProductRead and working the
	// board is ActionProductWork, both a member's; making, changing,
	// publishing and removing a product and its processes is
	// ActionProductManage, an administrator's. Ordering from the Store
	// in the organization's name is ActionProductOrder, also an
	// administrator's (ADR-0267).
	ActionProductRead   = "iam:product.read"
	ActionProductWork   = "iam:product.work"
	ActionProductManage = "iam:product.manage"
	ActionProductOrder  = "iam:product.order"

	// The organization's chat (ADR-0274). Reading the conversations a
	// member takes part in and marking them read is ActionChatRead, and
	// writing to a member, a bot or a group is ActionChatPost, both a
	// member's: who may read a conversation beyond the role is its
	// participants and a group's members.
	ActionChatRead = "iam:chat.read"
	ActionChatPost = "iam:chat.post"
	// ActionBotChat is chatting with one bot the organization placed on
	// a cluster, decided on that bot (ADR-0303): a member's, so an
	// organization narrows it with a forbid.
	ActionBotChat = "iam:bot.chat"

	// What an administrator reads of what happened in the organization
	// beyond the audit, and the mail they send to every member
	// (ADR-0282). Neither is a member's.
	ActionOrgEventRead = "iam:event.read"
	ActionOrgMailSend  = "iam:mail.send"

	// Presence and work items (ADR-0278). A member reads who is online
	// and what each has been given, reports their own presence and that
	// of the bots they own, gives work to a member or a bot, and moves
	// work they were given, gave or whose bot they own.
	ActionPresenceRead   = "iam:presence.read"
	ActionPresenceReport = "iam:presence.report"
	ActionWorkRead       = "iam:work.read"
	ActionWorkGive       = "iam:work.give"
	ActionWorkUpdate     = "iam:work.update"
	// The organization's documents (ADR-0277) and each Cowork page
	// (ADR-0356 decision 9). Reading them is ActionDocumentRead,
	// commenting on one is ActionDocumentComment, writing one, or
	// changing one a member may edit, is ActionDocumentWrite, and
	// changing a document's access, or any document whatever its
	// access, is ActionDocumentManage. A member's role holds the first
	// alone: the rest come to a member from the organization's default
	// role and from the shares of a page (ADR-0373).
	ActionDocumentRead    = document.ActionRead
	ActionDocumentComment = document.ActionComment
	ActionDocumentWrite   = document.ActionWrite
	ActionDocumentManage  = "iam:document.manage"
	// ActionDocumentErrand is having a personal bot of one's own do a
	// task on the page (ADR-0395 decision 11). An organization forbids
	// it where its pages are not to reach its members' own AIs.
	ActionDocumentErrand = "iam:document.errand"

	// Reading and writing the organization's tasks, and having a bot of
	// one's own do one (ADR-0467 decision 8).
	ActionTaskRead   = "iam:task.read"
	ActionTaskWrite  = "iam:task.write"
	ActionTaskErrand = "iam:task.errand"

	// Reading the bots an org holds and watching one work. The org
	// owns the constants for the reason it owns the policy ones: the
	// api server enforces them, and internal/bot does not import
	// this package — it derives an org's GRN through lib/grn
	// rather than depend on it. Reading a bot is ActionBotRead
	// (ADR-0203).
	// ActionBotWatch is watching a bot work (ADR-0022). Reading a
	// bot reports that it exists and what two parties say about its
	// state; watching exposes the content of its work, which an
	// organization may withhold from someone it lets read. No role
	// of the organization grants it: a policy carries it or nothing
	// does, and the owner role on one bot carries it for the member who
	// registered that bot (ADR-0351). It opens nothing of the bot's
	// memory, which is that member's by the registration (ADR-0393
	// decision 10).
	ActionBotWatch = "iam:bot.watch"
	// ActionBotPcHost is running a registered bot on a PC: revising the
	// SOUL it runs by, reporting how it is isolated and issuing the
	// credential its runtime connects with (ADR-0351). No role of the
	// organization grants it: the owner role on one bot carries it.
	ActionBotPcHost = "iam:bot.pc-host"
	// ActionBotRename is changing what the org calls a bot
	// (ADR-0119). It moves no value an operator reads.
	ActionBotRename = "iam:bot.rename"
	// ActionBotCreate is asking a delegated operator to create a bot
	// from an immutable template or profile it already allows
	// (ADR-0078). It chooses no execution setting.
	ActionBotCreate = "iam:bot.create"
	// ActionBotConfigure is asking a delegated operator to change a
	// bot's execution settings or profile: what runs on a host, which
	// membership alone does not grant (ADR-0078).
	ActionBotConfigure = "iam:bot.configure"
	// ActionEmailDomainManage is connecting and removing an
	// organization's email domains, and naming who is responsible for
	// email nobody is (garam's ADR-0482).
	ActionEmailDomainManage = "iam:email-domain.manage"
	// ActionEmailSend is sending an email from one of a bot's addresses
	// (ADR-0476 decision 20).
	ActionEmailSend = "iam:email.send"
	// ActionEmailRead is reading a bot's email, asked beside the rows
	// that say who reads it (ADR-0476 decision 20).
	ActionEmailRead = "iam:email.read"
	// ActionBotRecover is asking a delegated operator to replace a
	// bot's credential lineage, which fences every certificate it
	// held before (ADR-0078). Membership alone does not grant it.
	ActionBotRecover = "iam:bot.recover"
	// ActionBotReplace is asking a delegated operator to move an
	// existing bot to another controller under its GRN (ADR-0107).
	// It ends the bot's activation and fences every token and
	// certificate of its lineage, so membership alone does not grant
	// it.
	ActionBotReplace = "iam:bot.replace"

	// ActionBotTemplateRead is reading the templates the delegated
	// Operator has published (#1170). garam keeps no template of its own
	// (ADR-0117).
	ActionBotTemplateRead = "iam:bot-template.read"
	// ActionBotTemplatePublish is publishing the next immutable
	// version of a template the delegated Operator holds (#1170). It
	// edits no bot created from an earlier version.
	ActionBotTemplatePublish = "iam:bot-template.publish"

	// ActionExecutionProfileRead is reading the execution profiles the
	// delegated Operator has published. Publishing one stays with the
	// deployment, and no action here grants it (#1170).
	ActionExecutionProfileRead = "iam:execution-profile.read"
	// ActionBotExecutionRead is reading a bot's pending, rendered
	// and runtime-reported execution from the delegated Operator
	// (#1170). Reading a bot is reading its identity, and grants
	// none of this.
	ActionBotExecutionRead = "iam:bot.execution-read"

	// codehub's actions (ADR-0149). On the organization they cover
	// listing repositories, creating one, using codehub at all and
	// administering its runners, and on a repository that repository.
	// codehub asks for them through the policy service; nothing here
	// enforces them.
	ActionCodehubRepoRead         = "codehub:repo.read"
	ActionCodehubRepoWrite        = "codehub:repo.write"
	ActionCodehubRepoCreate       = "codehub:repo.create"
	ActionCodehubRunnerAdminister = "codehub:runner.administer"
	ActionCodehubOrgUse           = "codehub:org.use"
	ActionCodehubRepoRun          = "codehub:repo.run"
	ActionCodehubRepoDelete       = "codehub:repo.delete"
	ActionCodehubOrgDelete        = "codehub:org.delete"
	ActionCodehubRepoRelease      = "codehub:repo.release"
	ActionCodehubRepoPropose      = "codehub:repo.propose"
	ActionCodehubRepoImagePull    = "codehub:repo.image_pull"
	ActionCodehubRepoImagePush    = "codehub:repo.image_push"
	ActionCodehubRepoSecrets      = "codehub:repo.secrets"
)

// actions is every action above: the ones a browser-facing operation
// is checked against, and so the only ones worth asking about.
// codehub's are not among them: it asks the policy service itself, and
// no operation of this platform is checked against one.
var actions = []string{
	ActionOrgRead, ActionOrgUpdate, ActionOrgDelete, ActionOrgMemberList, ActionOrgInvite,
	ActionGroupCreate, ActionGroupRead, ActionGroupUpdate, ActionGroupDelete,
	ActionGroupMemberList, ActionGroupMemberAdd, ActionGroupMemberRemove,
	ActionProjectCreate, ActionProjectRead, ActionProjectUpdate, ActionProjectDelete,
	ActionProjectMemberList, ActionProjectMemberAdd, ActionProjectMemberRemove,
	ActionPolicyCreate, ActionPolicyRead, ActionPolicyUpdate, ActionPolicyAttach, ActionPolicyDetach, ActionPolicyDelete,
	ActionAuditRead, ActionPermitWrite,
	ActionOrgEdit, ActionOrgInvitationManage, ActionOrgMemberRole,
	ActionOrgMemberSuspend, ActionOrgMemberRemove, ActionConnectionManage,
	ActionTrustPolicyManage, ActionPluginManage, ActionGroupGrant,
	ActionProjectGrant, ActionPolicyLink,
	ActionOperatorRead, ActionOperatorRegister, ActionOperatorDelete,
	ActionOperatorReissue, ActionOperatorUpdate, ActionOperatorDelegate,
	ActionAppRead, ActionAppCreate, ActionAppUpdate, ActionAppDelete,
	ActionInstallationCreate, ActionInstallationRead, ActionInstallationUpdate,
	ActionInstallationDelete,
	ActionInstanceRead, ActionInstanceRegister, ActionInstanceUpdate,
	ActionInstanceReissue, ActionInstanceDelete, ActionBotPlace, ActionBotRead, ActionBotRegister,
	ActionProductRead, ActionProductWork, ActionProductManage, ActionProductOrder,
	ActionChatRead, ActionChatPost, ActionBotChat,
	ActionPresenceRead, ActionPresenceReport, ActionWorkRead, ActionWorkGive, ActionWorkUpdate,
	ActionDocumentRead, ActionDocumentComment, ActionDocumentWrite, ActionDocumentManage, ActionDocumentErrand, ActionTaskRead, ActionTaskWrite, ActionTaskErrand, ActionOrgEventRead, ActionOrgMailSend,
	ActionBotWatch, ActionBotPcHost, ActionBotRename, ActionBotCreate,
	ActionBotConfigure, ActionBotRecover, ActionBotReplace,
	ActionBotTemplateRead, ActionBotTemplatePublish,
	ActionEmailDomainManage, ActionEmailSend, ActionEmailRead,
	ActionExecutionProfileRead, ActionBotExecutionRead,
}

// Actions returns every action garam defines.
func Actions() []string {
	return slices.Clone(actions)
}

// IsAction reports whether a is an action garam defines. A role's
// wildcard such as `iam:org.*` matches any name with its prefix, so a
// caller asking about a name nothing defines would otherwise be
// allowed something no operation checks.
func IsAction(a string) bool {
	return slices.Contains(actions, a)
}

// machineActions is every bot, operator, app system and execution
// action a role grants but installing an app, one row each and in the
// order Actions answers them. An owner and an admin hold every row. A
// member holds the rows marked for it: it reads the operators, apps,
// installations and instances an org holds and registers none, because
// standing a machine identity up for the organization is the
// administrative act registering already looks like (ADR-0184 for an
// instance). It may
// create a bot from an allowed profile and read the published
// templates and profiles it chooses from, and may not configure a
// bot, publish a template or read a bot's execution.
//
// Bot, operator and app system actions are granted one at a time and
// never as a wildcard such as `iam:operator.*`: ADR-0012 puts
// provisioning outside garam, so a wildcard would grant in advance the
// actions no endpoint may offer. Deleting an operator is what that
// caution was for — it
// arrived after registering and reading, and a wildcard would have
// granted it before anyone decided it (ADR-0070).
var machineActions = []struct {
	action string
	member bool
}{
	{ActionOperatorRead, true},
	{ActionOperatorRegister, false},
	{ActionOperatorUpdate, false},
	{ActionOperatorDelete, false},
	{ActionOperatorReissue, false},
	{ActionOperatorDelegate, false},
	{ActionAppRead, true},
	{ActionAppCreate, false},
	{ActionAppUpdate, false},
	{ActionAppDelete, false},
	{ActionInstallationRead, true},
	{ActionInstallationDelete, false},
	{ActionInstanceRead, true},
	{ActionInstanceRegister, false},
	{ActionInstanceUpdate, false},
	{ActionInstanceReissue, false},
	{ActionInstanceDelete, false},
	{ActionBotPlace, false},
	{ActionBotRead, true},
	{ActionBotRegister, false},
	{ActionProductRead, true},
	{ActionProductWork, true},
	{ActionProductManage, false},
	{ActionProductOrder, false},
	{ActionChatRead, true},
	{ActionChatPost, true},
	{ActionBotChat, true},
	{ActionPresenceRead, true},
	{ActionPresenceReport, true},
	{ActionWorkRead, true},
	{ActionWorkGive, true},
	{ActionWorkUpdate, true},
	{ActionDocumentRead, true},
	{ActionDocumentComment, false},
	{ActionDocumentWrite, false},
	{ActionDocumentManage, false},
	{ActionDocumentErrand, true},
	{ActionTaskRead, true},
	{ActionTaskWrite, true},
	{ActionTaskErrand, true},
	{ActionOrgEventRead, false},
	{ActionOrgMailSend, false},
	{ActionBotRename, true},
	{ActionBotCreate, true},
	{ActionBotConfigure, false},
	{ActionBotRecover, false},
	{ActionBotTemplateRead, true},
	{ActionBotTemplatePublish, false},
	{ActionExecutionProfileRead, true},
	{ActionBotExecutionRead, false},
	{ActionBotReplace, false},
	{ActionEmailDomainManage, false},
	{ActionEmailSend, true},
	{ActionEmailRead, true},
}

// machineActionsHeld returns the machine actions an owner or admin
// holds, or with member set, the ones a member holds.
func machineActionsHeld(member bool) []string {
	var actions []string
	for _, a := range machineActions {
		if a.member || !member {
			actions = append(actions, a.action)
		}
	}
	return actions
}

// codehubActions is every codehub action an admin holds, one row each,
// and an owner holds them too. A member holds the rows marked for it:
// it reads repositories, pulls their images and uses codehub, and an owner's `permit` says
// who writes (ADR-0149 item 1). `codehub:org.delete` is the owner's
// alone and is named in its case of Actions (ADR-0206). Named one at a
// time and never as `codehub:*`, so an action a later milestone adds is
// granted when it is decided and not before.
var codehubActions = []struct {
	action string
	member bool
}{
	{ActionCodehubRepoRead, true},
	{ActionCodehubOrgUse, true},
	{ActionCodehubRepoWrite, false},
	{ActionCodehubRepoCreate, false},
	{ActionCodehubRunnerAdminister, false},
	{ActionCodehubRepoRun, false},
	{ActionCodehubRepoDelete, false},
	{ActionCodehubRepoRelease, false},
	{ActionCodehubRepoPropose, false},
	{ActionCodehubRepoImagePull, true},
	{ActionCodehubRepoImagePush, false},
	{ActionCodehubRepoSecrets, false},
}

// codehubActionsHeld returns the codehub actions an owner or admin
// holds, or with member set, the ones a member holds.
func codehubActionsHeld(member bool) []string {
	var held []string
	for _, a := range codehubActions {
		if a.member || !member {
			held = append(held, a.action)
		}
	}
	return held
}

// Actions returns the action patterns the role grants on an org and
// on the groups, projects, operators, bots and the codehub
// repositories it contains. The
// patterns feed IAM-style Allow statements; the evaluator resolves
// wildcards.
func (r Role) Actions() []string {
	switch r {
	case RoleOwner:
		return slices.Concat([]string{
			"iam:org.*", "iam:group.*", "iam:project.*", "iam:policy.*",
			ActionAuditRead, ActionPermitWrite, ActionInstallationCreate, ActionInstallationUpdate,
			ActionCodehubOrgDelete,
			// The parts of iam:org.update `iam:org.*` does not name.
			ActionConnectionManage, ActionTrustPolicyManage, ActionPluginManage,
		}, machineActionsHeld(false), codehubActionsHeld(false))
	case RoleAdmin:
		return slices.Concat([]string{
			ActionOrgRead, ActionOrgUpdate, ActionOrgMemberList, ActionOrgInvite,
			ActionOrgEdit, ActionOrgInvitationManage, ActionOrgMemberRole,
			ActionOrgMemberSuspend, ActionOrgMemberRemove,
			ActionConnectionManage, ActionTrustPolicyManage, ActionPluginManage,
			"iam:group.*", "iam:project.*", "iam:policy.*",
			ActionAuditRead,
		}, machineActionsHeld(false), codehubActionsHeld(false))
	case RoleMember:
		return slices.Concat([]string{
			ActionOrgRead, ActionOrgMemberList,
			ActionGroupRead, ActionGroupMemberList,
			ActionProjectRead, ActionProjectMemberList,
		}, machineActionsHeld(true), codehubActionsHeld(true))
	}
	return nil
}

// ActionsFor returns the union of the action patterns granted by the
// named roles, in the order the names appear. Groups and Projects
// carry role names as data, so an unknown name contributes nothing
// rather than failing the check.
func ActionsFor(names []string) []string {
	var actions []string
	for _, n := range names {
		r, err := ParseRole(n)
		if err != nil {
			continue
		}
		for _, a := range r.Actions() {
			if !slices.Contains(actions, a) {
				actions = append(actions, a)
			}
		}
	}
	return actions
}
