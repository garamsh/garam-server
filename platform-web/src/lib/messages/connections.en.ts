// The words of an organization's app connections (garam#3120, ADR-0342),
// in English. Merged into `en` in en.ts.
export const connectionsEn = {
  "connections.title": "Connectors",
  "connections.group": "Services",
  "connections.list": "Services",
  "connections.subject": "this organization's connected services",
  "connections.empty": "There is no service to connect or install yet.",
  "connections.offered": "Connect an account for bots to use.",
  "connections.notConnected": "Not connected",
  "connections.connectNamed": "Connect {name}",
  "connections.another": "Connect another account",
  "connections.connected": "Connected",
  "connections.reconnectNeeded": "Reconnect needed",
  "connections.reconnectNeededHint":
    "The service refused to renew this grant, so no bot is given its token until someone connects it again.",
  "connections.provider": "Service",
  "connections.scopes": "Scopes",
  "connections.noScopes": "The service's default",
  "connections.connectedBy": "Connected by",
  "connections.connectedAt": "Connected on",
  "connections.allowed": "Bots given its token",
  "connections.allowedAll": "Every bot of the organization",
  "connections.allowedNone": "No bot yet",
  "connections.allowedSome": "Chosen bots: {count}",
  "connections.allowListTitle": "Which bots may use it",
  "connections.allowAll": "Every bot of the organization",
  "connections.allowChosen": "Only the bots chosen here",
  "connections.noBots": "The organization has no bot to choose.",
  "connections.botsUnread":
    "garam could not read the organization's bots; the choice stays as it is.",
  "connections.saveAllowList": "Save",
  "connections.savingAllowList": "Saving…",
  "connections.allowListSaved": "Saved.",
  "connections.reconnect": "Connect again",
  "connections.disconnect": "Disconnect",
  "connections.disconnecting": "Disconnecting…",
  "connections.disconnectLabel": "Disconnect {name}",
  "connections.reconnectLabel": "Connect {name} again",
  "connections.name": "Name",
  "connections.nameHint":
    "How bots and this page name the connection: lowercase letters, digits and hyphens. A connection of the same service under this name is connected again.",
  "connections.connect": "Connect",
  "connections.connecting": "Opening the service…",
  "connections.invalid":
    "Give a name of lowercase letters, digits and hyphens, and choose a service.",
  "connections.result.connected": "{name} is connected.",
  "connections.result.connectedHint":
    "No bot is given its token until you choose which may use it.",
  "connections.result.denied": "{name} was not connected.",
  "connections.result.deniedHint":
    "The service's consent was declined, so nothing was kept.",
  "connections.result.failed": "{name} could not be connected.",
  "connections.result.failedHint":
    "The service's answer could not be completed, or the request ran out. Start again.",
  "connections.personOnly": "An automation cannot use it.",
  "connections.everyScope":
    "{name} asks for everything you can do there, whatever your bots use. garam then limits each tool by this connection’s own list.",
  "connections.chosenThere":
    "You choose the permissions on {name}’s page, and what you choose holds for everyone of your company there.",
  "connections.bot.unread":
    "garam could not read this bot's connectors. Try again.",
  "connections.bot.none": "This bot has no connector.",
  "connections.bot.noneAllowed":
    "No connected service allows this bot. Choose which bots may use each one in Connectors.",
  "connections.bot.add": "Add",
  "connections.bot.allow": "Always allow",
  "connections.bot.allowHint": "Uses it without asking",
  "connections.bot.ask": "Always ask",
  "connections.bot.askHint": "Asks before it sends or changes anything",
  "connections.bot.valueOf": "Whether {name} asks",
  "connections.bot.removeNamed": "Remove {name}",
  "connections.bot.reconnect": "Needs to be reconnected in Connectors",
  "connections.bot.open": "Open Connectors",
  "connections.bot.blocked": "Blocked by a rule",
  "connections.bot.unusable": "It cannot be used",
  "connections.bot.sameService": "The bot already has this service another way",
  "connections.bot.shell":
    "The bot uses it from its shell. It cannot ask first.",
  "connections.bot.noAsk": "garam cannot ask before the bot uses it.",
  "connections.bot.asksGoTo": "Asks go to",
  "connections.bot.nobody": "Nobody",
  "connections.bot.unanswered":
    "Nobody is named, so what would be asked is refused.",
  "connections.bot.earlierMail":
    "{name} will also be able to read this bot’s earlier mail.",
  "connections.bot.change": "Change",
  "connections.signIn": "Sign in to {name} in the new tab and allow access.",
  "connections.waiting": "Waiting for {name}",
  "connections.openAgain": "Open {name} again",
  "connections.ended.denied":
    "{name} did not allow access, so nothing was connected.",
  "connections.ended.failed": "{name} could not be connected. Start again.",
  "connections.close": "Close",
  "connections.tryAgain": "Try again",
  "connections.result.slack_workspace_taken":
    "Another organization has connected this Slack workspace. Whoever looks after the workspace can remove garam in Slack, and then you can connect it here.",
  "connections.result.slack_other_workspace":
    "This is not the workspace that is connected. Disconnect that one first to connect another.",
  "connections.result.slack_enterprise":
    "garam was installed for a whole Slack Enterprise organization, and it takes one workspace. Install it in one workspace and connect again.",
} as const;
