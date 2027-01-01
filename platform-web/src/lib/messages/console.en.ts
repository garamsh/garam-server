// The console shell's words, in English. Merged into `en` in en.ts.
export const consoleEn = {
  // The Teams screen's blocks (teams-home.tsx).
  "console.teamsHome.create": "Create team",
  "console.teamsHome.find": "Find teams",
  "console.teamsHome.subteams": "Subteams",
  "console.teamsHome.seats": "Bot seats",
  "console.teamsHome.seatCount": "{total} ({open} open)",
  "console.teamsHome.empty": "No members",
  "console.teamsHome.none": "None",

  // The console's error boundary (error.tsx).
  "console.error.title": "This page didn’t load",
  "console.error.body":
    "Something went wrong on our side while loading it. Try again, and if it keeps happening, share the reference below with your administrator.",
  "console.error.lost":
    "The connection was lost while it was loading. It loads again by itself once you are back online.",
  "console.error.reference": "Reference",
  "console.loading": "Loading",

  // The CLI sign-in page (device/page.tsx).
  "console.device.pageTitle": "Sign in the CLI — garam",
  "console.device.body": "This lets the CLI act as {who}.",
  "console.device.you": "you",

  // The sessions page (sessions/page.tsx).
  "console.sessions.subject": "your sessions",

  // The password form on that page.
  "console.password.title": "Change password",
  "console.password.current": "Current password",
  "console.password.new": "New password",
  "console.password.hint":
    "At least 15 characters. Your other sessions are signed out.",
  "console.password.submit": "Change password",
  "console.password.changing": "Changing…",
  "console.password.changed": "Password changed.",
  "console.password.wrong": "The current password is wrong.",
  "console.password.length": "The new password must be 15 to 128 characters.",
  "console.password.none": "This account has no password.",
  "console.password.tooMany": "Too many attempts. Try again later.",
  "console.ways.emailPassword": "Email and password",
  "console.ways.connect": "Connect",
  "console.ways.disconnect": "Disconnect",
  "console.ways.addedOn": "Added {date}",
  "console.ways.more": "More",

  // Deleting the account, at the end of that page (garam ADR-0420).
  "console.deletion.button": "Delete account",
  "console.deletion.unavailable": "Account deletion is not available yet.",
  "console.deletion.line":
    "You are signed out everywhere now, and your account is erased for good in 7 days.",
  "console.deletion.account": "Account: {name}",
  "console.deletion.keep":
    "To keep the account, sign in again within 7 days and choose “Keep account”.",
  "console.deletion.service": "{n} service you connected is disconnected now.",
  "console.deletion.services":
    "{n} services you connected are disconnected now.",
  "console.deletion.apple":
    "Remove garam under “Sign in with Apple” in your Apple Account settings.",
  "console.deletion.stays":
    "What you wrote for an organization stays without your name. The names and instructions of your bots there stay too.",
  "console.deletion.pages":
    "An owner will be able to see the organization’s pages that only you could.",
  "console.deletion.pc":
    "Bots and documents on your PC stay. Delete them in the app.",
  "console.deletion.pending": "Deleting…",
  "console.deletion.first": "Hand over or delete these first:",
  "console.deletion.handOver": "Hand over",
  "console.deletion.handOverOrg": "Hand over {org}",
  "console.deletion.deleteOrg": "Delete",
  "console.deletion.deleteOrgNamed": "Delete {org}",

  // The "Your access" panel (your-access.tsx, access-reading.ts).
  "console.access.title": "Your access",
  "console.access.everything": "You can do everything.",
  "console.access.cannot": "You can't {what}.",
  "console.access.details": "Details",
  "console.access.allowed": "Allowed",
  "console.access.denied": "Not allowed",
  "console.access.unknown": "Decided when you act",
  "console.access.missing": "Missing ",
  "console.access.deniedBy": "Denied by ",
  "console.access.holdersForbidden": "Holders not shown.",
  "console.access.noneFirstFifty": "No one in the first fifty holds it.",
  "console.access.none": "No one holds it.",
  "console.access.whoCan": "Who can:",
  "console.access.andMore": "and more",
  "console.access.unnamed": "A member with no name on record",
  "console.access.orgRole": "Your organization role {role}",
  "console.access.projectRole": "Project {name}'s role {role}",
  "console.access.groupRole": "Team {name}'s role {role}",
  "console.access.roleLink": "A role {role} link",
  "console.access.guardrail": "Guardrail {policy}",
  "console.access.permit": "Permit {policy}",
  "console.access.systemPolicy": "System policy {policy}",
  "console.access.policy": "Policy {policy}",
  "console.access.policyOther": "of another organization",
  "console.access.evaluateFailed": "Policy {policy} failed to evaluate",
  "console.access.evaluateFailedNamed":
    "Policy {policy} failed to evaluate: {error}",
  "console.access.refused": "The question was refused",
  "console.access.refusedNamed": "The question was refused: {error}",

  // Membership (membership/): the add form, the table and the dialog.
  "console.membership.addTitle": "Add a member",
  "console.membership.groupMembers": "Members",
  "console.membership.groupAgents": "Agents",
  "console.membership.memberOrAgent": "Member or agent",
  "console.membership.chooseWho": "Choose who to add",
  "console.membership.adding": "Adding…",
  "console.membership.addTo": "Add to {noun}",
  "console.membership.added": "Added {name}.",
  "console.membership.unlistedNote":
    "This organization's {names} are not listed to you, so none of them can be chosen here.",
  "console.membership.noneOutside":
    "No one you can list is outside this {noun}.",
  "console.membership.allIn":
    "Every member and agent of this organization is already in this {noun}.",
  "console.membership.owner": "Owner: {owner}",
  "console.membership.columnMember": "Member",
  "console.membership.columnType": "Type",
  "console.membership.columnStatus": "Status",
  "console.membership.missing": "Not found in this organization",
  "console.membership.notChecked": "Not checked",
  "console.membership.listedRefused":
    "This organization's {listed} are not listed to you",
  "console.membership.listed": "In this organization",
  "console.membership.columnActions": "Actions",
  "console.membership.tableLabel": "Members of {name}",
  "console.membership.searchPlaceholder": "Search members",
  "console.membership.emptyTitle": "No members",
  "console.membership.typeGroup": "Team",
  "console.membership.typeMember": "Person",
  "console.membership.typeAgent": "Bot",
  "console.membership.typeUnknown": "Unknown",
  "console.membership.unlistedMembers": "members",
  "console.membership.unlistedAgents": "agents",
  "console.membership.unlistedRegisteredBots": "registered bots",
  "console.membership.remove": "Remove",
  "console.membership.removeAria": "Remove {label} from {name}",
  "console.membership.removeTitle": "Remove {label} from {name}?",
  "console.membership.removeBody":
    "Only this {noun} membership goes; nothing else changes.",
  "console.membership.removeConfirm": "Remove from {noun}",
  "console.membership.removing": "Removing…",

  // The scope nouns the membership sentences name.
  "console.membership.noun.group": "team",
  "console.membership.noun.project": "project",
  "console.membership.plural.groups": "teams",
  "console.membership.plural.projects": "projects",

  // The member list (_components/member-list.tsx): the people and the
  // agents tables, their filters and the add-to-a-group dialog.
  "console.memberList.columnName": "Name",
  "console.list.range": "{from}–{to} of {total}",
  "console.list.previous": "Previous page",
  "console.list.next": "Next page",
  "console.memberList.find": "Find members",
  "console.memberList.status": "Status",
  "console.memberList.anyStatus": "Any status",
  "console.memberList.active": "Active",
  "console.memberList.joined": "Joined",
  "console.memberList.teams": "Teams",
  "console.memberList.noTeam": "None",
  "console.memberList.makeRole": "Make {role}",
  "console.memberList.sentBy": "Sent by",
  "console.memberList.cancelInvitation": "Cancel invitation",
  "console.memberList.invitations": "Invitations",
  "console.memberList.columnStatus": "Doing",
  "console.memberList.columnRunsOn": "Runs on",
  "console.memberList.columnLastReport": "Last report",
  "console.memberList.never": "Never",
  "console.memberList.actions": "Actions",
  "console.memberList.actionsFor": "Actions for {name}",
  "console.memberList.open": "Open",
  "console.memberList.addToGroupItem": "Add to a team…",
  "console.memberList.countBots": "{count} bots",
  "console.memberList.chooseA": "Choose a {name}",
  "console.memberList.aMember": "A member",
  "console.memberList.noGroupToAdd": "No team you may add to.",
  "console.memberList.addToGroup": "Add to team",
  "console.memberList.tableBots": "Bots",
  "console.memberList.group": "Team",
  "console.memberList.search": "Filter by name or identifier",
  "console.memberList.select": "Select {name}",
  "console.memberList.addToGroupTitle": "Add {who} to a team?",
  "console.memberList.addToGroupBody":
    "Each gains what the team's policies grant.",
  "console.memberList.addedOne": "Added 1 member",
  "console.memberList.addedMany": "Added {count} members",
  "console.memberList.any": "Any",

  // Agent health (_components/agent-status.ts): the two reported states
  // and the sentences derived from them (ADR-0053).
  "console.agentStatus.settingUp": "Setting up",
  "console.agentStatus.done": "Done",
  "console.agentStatus.failed": "Failed",
  "console.agentStatus.noReportYet": "No report yet",
  "console.agentStatus.connected": "Connected",
  "console.agentStatus.lost": "Lost",
  "console.agentStatus.notChecked": "Not checked",
  "console.agentStatus.nothingRuns": "Nothing runs it now.",
  "console.agentStatus.reportingNormally": "Reporting normally on {place}.",
  "console.agentStatus.stillStarting": "Still starting on {place}.",
  "console.agentStatus.noReportOn": "No report from it, on {place}.",
  "console.agentStatus.setupFailed": "{place} could not set up this bot.",
  "console.agentStatus.reportsHidden": "Reports are not shown to you.",
  "console.agentStatus.nothingRunsYet": "Nothing runs it yet.",

  // The bot's status card (agents/[agent]/_components/bot-status-card.tsx):
  // how long the state has held, where the time is a tooltip element the
  // card puts at {time}.
  "console.botStatus.since": "Since {time}",
  "console.botStatus.sinceFor": "Since {time} — {duration}",

  // What a person reads when garam refuses a request or cannot be
  // reached. The English is the platform SDK's own sentences word for
  // word.
  "console.refusal.unauthenticated":
    "Your session has ended. Sign in again to continue.",
  "console.refusal.permissionDenied":
    "You don't have permission to do this. An owner or admin of the organization can grant it.",
  "console.refusal.notFound":
    "This no longer exists. It may have been deleted — reload the page to see what's there now.",
  "console.refusal.alreadyExists":
    "That already exists, so nothing was changed.",
  "console.refusal.tooManyRequests":
    "garam is receiving too many requests. Wait a moment and try again.",
  "console.refusal.unreachable":
    "garam can't be reached right now. Try again in a moment.",
  "console.refusal.invitation.notFound":
    "This invitation link isn't valid. Check that you opened the whole link, or ask for a new invitation.",
  "console.refusal.invitation.spent":
    "This invitation can no longer be used: it was already accepted or it has expired. Ask an admin of the organization for a new one.",
  "console.refusal.deviceCode.invalid":
    "That code isn't waiting for approval. Check it against your terminal, or run garam login again: a code lasts ten minutes.",
  "console.refusal.session.ended": "That session has already ended.",
  "console.refusal.order.limited":
    "This order wasn't placed: the maker takes no more orders from you today, or no more this month, or its bots have spent the hours it allows. Try again later.",
  "console.refusal.invitation.alreadyMember":
    "You're already a member of this organization.",
  "console.refusal.register.usernameTaken":
    "That username is taken. Choose another one.",
  "console.refusal.reason.change_not_applied":
    "Your change is saved but not yet in effect. Wait a moment and check again; don't repeat the request.",
  "console.refusal.reason.change_refused":
    "Your change is saved but the policy service refused it, so it will not take effect on its own. Don't repeat the request; ask whoever runs garam to look at it.",
  "console.refusal.reason.invitation_accepted":
    "This invitation has already been used. Ask an admin of the organization for a new one.",
  "console.refusal.reason.invitation_expired":
    "This invitation has expired. Ask an admin of the organization to send you a new one.",
  "console.refusal.reason.invitation_other_account":
    "This invitation was sent to a different email address than the one this account signs in with. Sign in with the account for that address to accept it.",
  "console.refusal.reason.mail_unconfigured":
    "This garam doesn't send email. Copy the invitation link and send it yourself.",
  "console.refusal.reason.mail_suppressed":
    "Email to this address bounced or was reported as spam, so garam doesn't send to it. Create a link instead.",
  "console.refusal.reason.mail_rate_limited":
    "This organization has sent as many invitation emails as it can for now. Try again in an hour, or create a link instead.",
  "console.refusal.reason.mail_failed":
    "The invitation email couldn't be sent, so no invitation was made. Try again, or create a link instead.",
  "console.refusal.reason.key_issuance_unconfigured":
    "This garam doesn't issue operator keys: its machine token URL isn't set. Whoever runs garam sets it.",
  "console.refusal.reason.last_owner":
    "An organization keeps at least one owner. Make another member an owner first, or delete the organization.",
  "console.refusal.reason.org_busy":
    "The organization was being changed, so nothing was done. Try again in a moment.",
  "console.refusal.reason.cluster_subscription":
    "A bot that runs on a cluster reaches its model with an API key. Set it to sign in with an API key.",
  "console.refusal.reason.no_model_route":
    "Register a model route and its key on the cluster first. The bot reaches its model through them, so it isn't made without one.",
  "console.refusal.reason.cluster_update_needed":
    "Update the cluster's connector first.",
  "console.refusal.hostNotListed":
    "{host} is not in the organization's addresses. Add it in the organization's General settings.",
  "console.refusal.reason.plugins_unsupported":
    "This bot's cluster doesn't take workspace plugins yet: its definitions are older than interface 1 release 0.15.0, or garam can't tell which they are. Whoever runs the cluster upgrades them.",
  "console.refusal.unmapped":
    "garam couldn't complete this request. It answered: “{message}”",
  "undo.action": "Undo",
  "toast.close": "Close",
  "toast.region": "Notifications",
  "undo.failed": "Try again in a moment.",
  "undo.notUndone": "That was not undone.",
  "undo.roleFailed": "{name}'s role was not changed.",
  "undo.suspendFailed": "{name} was not suspended.",
  "undo.resumeFailed": "{name} was not resumed.",
  "undo.removeFailed": "{name} was not removed.",
  "undo.cancelFailed": "The invitation was not cancelled.",
  "undo.removing": "{name} will be removed.",
  "undo.removed": "{name} was removed.",
  "undo.roleChanging": "Changing {name} to {role}…",
  "undo.roleChanged": "{name} is now {role}.",
  "undo.suspending": "Suspending {name}…",
  "undo.suspended": "{name} is suspended.",
  "undo.resuming": "Resuming {name}…",
  "undo.resumed": "{name} is resumed.",
  "console.memberList.suspendItem": "Suspend",
  "console.memberList.resumeItem": "Resume",
  "console.memberList.suspendedChip": "Suspended",
  "undo.cancelling": "The invitation will be cancelled.",
  "undo.cancelled": "The invitation was cancelled.",
  "console.memberList.removeItem": "Remove from organization",

  // The account screen and the page of a removed address (garam
  // ADR-0476).
  "console.account.title": "My account",
  "console.account.other":
    "This browser is signed in to a different account than the app.",
  "console.account.current": "Signed in as {name}",
  "console.account.switch": "Sign in with another account",
  "console.account.changed":
    "This browser’s sign-in changed, so nothing was done. Reload the page.",
  "console.inApp.title": "This is done in the app",
  "console.inApp.download": "Get the app",

  "console.group.access": "People and access",
  "console.group.bots": "Bots",
  "console.group.org": "Organization",
  "console.menu.members": "Members",
  "console.menu.teams": "Teams",
  "console.menu.permissions": "Permissions",
  "console.menu.access": "Access log",
  "console.menu.work": "Work",
  "console.menu.clusterBots": "Cluster bots",
  "console.menu.skills": "Skills",
  "console.menu.connectors": "Connectors",
  "console.menu.products": "Products",
  "console.menu.settings": "Settings",
  "console.help": "Help",
  "console.menu": "Console",
  "console.menu.open": "Open the menu",
  "console.menu.close": "Close the menu",
  "console.crumbs": "Breadcrumb",
  "console.search": "Search members, teams and rules",
  "console.search.open": "Search",
  "console.search.close": "Close search",
  "console.search.reading": "Searching…",
  "console.search.none": "Nothing found",
  "console.search.failed": "The search did not answer.",
  "console.kind.rules": "Rules",
  "console.kind.bots": "Bots",
  "console.kind.projects": "Projects",
  "console.roleOf": "{role} of {org}",
  "console.themeSystem": "Same as system",
} as const;
