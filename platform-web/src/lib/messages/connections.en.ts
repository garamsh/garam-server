// The words of an organization's app connections (garam#3120, ADR-0342),
// in English. Merged into `en` in en.ts.
export const connectionsEn = {
  "connections.pageTitle": "Connectors — garam",
  "connections.title": "Connectors",
  "connections.description": "The services bots use and where bots run.",
  "connections.group": "Services",
  "connections.list": "Connected services",
  "connections.subject": "this organization's connected services",
  "connections.none": "No service is connected yet.",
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
  "connections.allowedSome": "{count} chosen bots",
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
  "connections.formTitle": "Connect a service",
  "connections.name": "Name",
  "connections.nameHint":
    "How bots and this page name the connection: lowercase letters, digits and hyphens. A connection of the same service under this name is connected again.",
  "connections.chooseProvider": "Service",
  "connections.connect": "Connect",
  "connections.connecting": "Opening the service…",
  "connections.invalid":
    "Give a name of lowercase letters, digits and hyphens, and choose a service.",
  "connections.noProviders":
    "This deployment lets no service be connected. Its operator lists the services garam may connect.",
  "connections.result.connected": "{name} is connected.",
  "connections.result.connectedHint":
    "No bot is given its token until you choose which may use it.",
  "connections.result.denied": "{name} was not connected.",
  "connections.result.deniedHint":
    "The service's consent was declined, so nothing was kept.",
  "connections.result.failed": "{name} could not be connected.",
  "connections.result.failedHint":
    "The service's answer could not be completed, or the request ran out. Start again.",
} as const;
