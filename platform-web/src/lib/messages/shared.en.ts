// The words the shared components and the console's shell speak, in
// English. Merged into `en` in en.ts.
export const sharedEn = {
  "shared.copied": "Copied",
  "shared.copyFailed": "Copy failed — select the text instead",
  "shared.copyLabel": "Copy {label}",
  "shared.copyIdentifier": "Copy identifier",
  "shared.copyIdentifierOf": "Copy the identifier of {label}: {value}",
  "shared.copyBlocked": "Couldn't copy: this browser blocked the clipboard.",
  "shared.diffNone": "No changes",
  "shared.diffCounts": " ({added} lines added, {removed} removed)",
  "shared.diffAdded": "Added: ",
  "shared.diffRemoved": "Removed: ",
  "shared.diffRegion": "Lines from {before} to {after}",
  "shared.copy": "Copy",
  "shared.download": "Download",
  "shared.downloaded": "Downloaded",
  "shared.downloadFailed": "Download failed. Copy it instead.",
  "shared.copyFailedManual": "Copy failed. Select it and copy it yourself.",
  "shared.done": "Done",
  "shared.cancel": "Cancel",
  "shared.selected": "{count} selected",
  "shared.selectAll": "Select every row shown",
  "shared.noMatch": "Nothing matches “{query}”.",
  "shared.pages": "{label} pages",
  "shared.range": "{first}–{last} of {total}",
  "shared.previous": "Previous",
  "shared.next": "Next",
  "shared.typeToConfirm": "Type {phrase} to confirm",
  "shared.unsent":
    "garam didn't answer, so this may or may not have been saved. Check before trying again.",
  "shared.cannotView": "You can't view {subject}",
  "shared.apiUnreachableTitle": "Cannot reach the API",
  "shared.apiUnreachableBody":
    "This page can't show {subject} until garam answers. Try again shortly.",
  "shared.notFoundTitle": "Page not found",
  "shared.notFoundBody":
    "This page doesn’t exist, or you don’t have access to it. Check the address, or start again from your organizations.",
  "shared.yourOrganizations": "Your organizations",
  "shared.role.owner": "Owner",
  "shared.role.admin": "Admin",
  "shared.role.member": "Member",
  "shared.hideSidebar": "Hide sidebar",
  "shared.showSidebar": "Show sidebar",
  "shared.star": "Star {name}",
  "shared.controlBlockedTitle": "The control service can't be used here",
  "shared.openPlaces": "Open places",
  "shared.openCluster": "Open the cluster",
  "shared.storedAck": "I have stored the {noun}. It won't be shown again.",
  "shared.starUnread":
    "Your session could not be read. Reload to star this bot.",
  "shared.unsentInstance":
    "garam didn't answer, so the instance may or may not have been created. Check the instance list before trying again.",
  "shared.unsentApp":
    "garam didn't answer, so the app may or may not have been installed. Check the app list before trying again.",
  "shared.unsentOperator":
    "garam didn't answer, so the operator may or may not have been registered. Check the operator list before trying again.",
  "shared.makeRole": "Make {role}",
  "shared.makeRoleTitle": "Make {name} {role}?",
  "shared.makeRolePending": "Changing…",
  "shared.roleEffect.owner":
    "An owner manages the organization, its owners and its deletion.",
  "shared.roleEffect.admin": "An admin manages members, teams and projects.",
  "shared.roleEffect.member":
    "A member uses what the organization shares with them.",
  "shared.admitsAs": "Admits one member as {role}, once.",
  "shared.somethingWrong": "Something went wrong",
  "shared.tryAgain": "Try again",
} as const;
