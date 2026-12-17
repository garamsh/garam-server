// The words of the screens where an organization asks a member to
// create a bot for it (ADR-0257), in English. Merged into `en` in en.ts.
export const botRequestsEn = {
  "botRequests.title": "Bots requested of members",
  "botRequests.description":
    "Bots this organization asked a member to create. A bot made this way belongs to the organization and stays when the member leaves.",
  "botRequests.pageTitle": "Bots requested of members — garam",
  "botRequests.open": "Waiting for an answer",
  "botRequests.answered": "Answered",
  "botRequests.noneOpen": "No request is waiting for an answer.",
  "botRequests.noneAnswered": "No request has been answered.",
  "botRequests.colName": "Bot",
  "botRequests.colPerson": "Asked of",
  "botRequests.colBy": "Asked by",
  "botRequests.colState": "State",
  "botRequests.colOwner": "Owned by",
  "botRequests.colAnswered": "Answered",
  "botRequests.state.asked": "Waiting",
  "botRequests.state.accepted": "Accepted",
  "botRequests.state.refused": "Refused",
  "botRequests.state.withdrawn": "Withdrawn",
  "botRequests.state.lapsed": "Expired",
  "botRequests.ownedBy.organization": "This organization",
  "botRequests.soulShown": "Show the SOUL",
  "botRequests.bot": "Created as {bot}",
  "botRequests.link": "Bots requested of members",
  "botRequests.back": "Registered bots",
  "botRequests.ask": "Ask a member to create a bot",
  "botRequests.askTitle": "Ask a member to create a bot",
  "botRequests.askBody":
    "The member reads the SOUL below and accepts or refuses. If they accept, the bot is created and belongs to this organization. The SOUL cannot be changed after it is sent; withdraw the request and ask again to change it.",
  "botRequests.askMember": "Member",
  "botRequests.askName": "Bot name",
  "botRequests.askSoul": "SOUL",
  "botRequests.askConfirm": "Send request",
  "botRequests.askPending": "Sending…",
  "botRequests.askDismiss": "Do not send",
  "botRequests.askRefused": "Choose a member, name the bot and write its SOUL.",
  "botRequests.askNoMembers":
    "The members could not be read, so no one can be asked now.",
  "botRequests.withdraw": "Withdraw",
  "botRequests.withdrawTitle": "Withdraw this request?",
  "botRequests.withdrawBody":
    "The member can no longer accept it. No bot is created.",
  "botRequests.withdrawPending": "Withdrawing…",
  "botRequests.withdrawDismiss": "Keep it",
  "botRequests.withdrawRefused": "Name the request to withdraw.",
  "botRequests.readRefused":
    "You cannot read the bots this organization asked members to create.",
  "botRequests.unreachable":
    "garam did not answer, so the requests are not shown.",
  "botRequests.hostedBy": "{name}'s PC, by accepting the request",
  "botRequests.hostIsolation.isolated": "Isolated",
  "botRequests.hostIsolation.on_this_pc":
    "Not isolated: reaches the PC's files",
  "botRequests.hostIsolation.unknown": "Isolation not reported",
} as const;
