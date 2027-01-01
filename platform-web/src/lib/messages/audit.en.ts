// The words of a refused audit read, the sessions list and the CLI sign-in
// form, in English. Merged into `en` in en.ts.
export const auditEn = {
  "sessions.browser": "Browser",
  "sessions.cli": "Terminal",
  "sessions.cliOn": "Terminal on {name}",
  "sessions.signedInOn": "Signed in {date}",
  "sessions.revokeTitle": "Sign out of {name}?",
  "sessions.revokeHere": "This signs you out here.",
  "sessions.revokeElsewhere": "It stops working from its next request.",
  "device.signedInTitle": "The CLI is signed in",
  "device.signedInBody": "Return to your terminal.",
  "device.deniedTitle": "Sign-in denied",
  "device.deniedBody": "The CLI was not signed in.",
  "device.goToOrgs": "Go to your organizations",
  "device.code": "Code",
  "device.saving": "Saving…",
  "device.approve": "Approve",
  "device.deny": "Deny",
  "audit.sideRefused": "You can't view {subject}.",
} as const;
