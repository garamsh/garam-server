// The console shell's words, in English. Merged into `en` in en.ts.
export const consoleEn = {
  "locale.label": "Language",
  "locale.en": "English",
  "locale.ko": "한국어",

  // The console's error boundary (error.tsx).
  "console.error.title": "This page didn’t load",
  "console.error.body":
    "Something went wrong on our side while loading it. Try again, and if it keeps happening, share the reference below with your administrator.",
  "console.error.reference": "Reference",
  "console.loading": "Loading",

  // The CLI sign-in page (device/page.tsx).
  "console.device.pageTitle": "Sign in the CLI — garam",
  "console.device.body": "This lets the CLI act as {who}.",
  "console.device.you": "you",

  // The sessions page (sessions/page.tsx).
  "console.sessions.pageTitle": "Sessions — garam",
  "console.sessions.subject": "your sessions",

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
  "console.access.groupRole": "Group {name}'s role {role}",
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
  "console.membership.typeGroup": "Group",
  "console.membership.typeMember": "Member",
  "console.membership.typeAgent": "Agent",
  "console.membership.typeUnknown": "Unknown",
  "console.membership.unlistedMembers": "members",
  "console.membership.unlistedAgents": "agents",
  "console.membership.unlistedRegisteredBots": "registered bots",
  "console.membership.remove": "Remove",
  "console.membership.removeAria": "Remove {label} from {name}",
  "console.membership.removeTitle": "Remove {label} from {name}?",
  "console.membership.removeBody":
    "Only this {noun} membership goes. Nothing else changes in the organization or in other {plural}.",
  "console.membership.removeConfirm": "Remove from {noun}",
  "console.membership.removing": "Removing…",

  // The scope nouns the membership sentences name.
  "console.membership.noun.group": "group",
  "console.membership.noun.project": "project",
  "console.membership.plural.groups": "groups",
  "console.membership.plural.projects": "projects",
} as const;
