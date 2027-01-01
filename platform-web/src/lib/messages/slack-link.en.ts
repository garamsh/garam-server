// The words of linking one's own Slack account (garam ADR-0485 decisions
// 3 and 15, ADR-0478 decision 5), in English. Merged into `en` in en.ts.
export const slackLinkEn = {
  "slackLink.title": "Link my Slack account",
  "slackLink.subject": "your Slack account",
  "slackLink.body":
    "Once it is linked, you can call {org}'s bots from Slack as {who}.",
  "slackLink.asks":
    "garam asks Slack who you are, and nothing else. It keeps no password and no token of yours.",
  "slackLink.start": "Sign in to Slack",
  "slackLink.starting": "Opening Slack…",
  "slackLink.again": "Sign in to Slack again",
  "slackLink.linked": "Your Slack account is linked.",
  "slackLink.linkedNamed": "Your Slack account {name} is linked.",
  "slackLink.back": "You can go back to the app.",
  "slackLink.notConnected": "{org} has not connected Slack.",
  "slackLink.notConnectedBody":
    "An owner or an administrator connects it under Connectors.",
  "slackLink.failed": "Your Slack account was not linked.",
  "slackLink.slack_other_workspace":
    "You signed in to a Slack workspace that {org} did not connect. Sign in to {org}'s workspace.",
  "slackLink.slack_denied":
    "Slack did not allow it, so your account was not linked.",
  "slackLink.slack_account_taken":
    "Another member has already linked this Slack account.",
  "slackLink.slack_link_expired":
    "It was not finished in this browser within ten minutes.",
  "slackLink.slack_no_answer": "Slack did not answer. Try again in a moment.",
  "slackLink.startInApp": "Start again from the app.",
} as const;
