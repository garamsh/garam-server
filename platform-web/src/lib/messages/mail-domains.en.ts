// The words of the domains bots have mail at (ADR-0476), in English.
// Merged into `en` in en.ts.
export const mailDomainsEn = {
  "mailDomains.title": "Mail domains",
  "mailDomains.subject": "this organization's mail domains",
  "mailDomains.empty":
    "No domain yet. Connect one to give bots a mail address.",
  "mailDomains.sendingStopped":
    "Sending is stopped for your organization. Contact support.",
  "mailDomains.ascii": "Written {name} in DNS",
  "mailDomains.connect": "Connect domain",
  "mailDomains.connecting": "Connecting…",
  "mailDomains.connectBody":
    "Bots send and receive mail at addresses of this domain. The next screen lists the records to add.",
  "mailDomains.field": "Domain for bot mail",
  "mailDomains.inUse":
    "{domain} already receives mail. Use a subdomain so that mail is not interrupted.",
  "mailDomains.use": "Use {domain}",
  "mailDomains.badName": "{domain} can’t be connected. Check the name.",
  "mailDomains.limit":
    "No more domains can be added now. Remove one, or try again later.",
  "mailDomains.already": "{domain} is already in the list.",
  "mailDomains.state.pending": "Waiting for records",
  "mailDomains.state.blocked": "Can’t connect yet",
  "mailDomains.state.connected": "Connected",
  "mailDomains.state.deaf": "Can’t receive mail",
  "mailDomains.state.doubted": "Checking again",
  "mailDomains.state.stopped": "Mail is stopped",
  "mailDomains.state.ended": "Not connected",
  "mailDomains.state.unknown": "Not working",
  "mailDomains.add": "Add these {count} records where you manage {parent}.",
  "mailDomains.addOne": "Add this record where you manage {parent}.",
  "mailDomains.addHint":
    "Mail you already use at {parent} keeps working as before. We check every few minutes, so you can close this page.",
  "mailDomains.otherValue":
    "This domain is connected to another organization. If it is yours now, delete the old _garam record and add the one below.",
  "mailDomains.otherMail":
    "Mail for {domain} still goes to another service. Delete that service’s MX record where you manage {parent}.",
  "mailDomains.otherRecord":
    "A record that is not in the list below keeps {domain} from connecting. Delete the one that conflicts with it where you manage {parent}.",
  "mailDomains.connectedText": "Connected. Bots can use addresses at {domain}.",
  "mailDomains.sendsOnly": "Connected. Bots can send mail from {domain}.",
  "mailDomains.deafMissing":
    "Bots can’t receive mail. The MX record is missing where you manage {parent}.",
  "mailDomains.deafWrong":
    "Bots can’t receive mail. The MX record is wrong where you manage {parent}.",
  "mailDomains.doubted":
    "The last check did not find every record. Mail from bots waits until the next one, in a few minutes.",
  "mailDomains.stoppedUnread":
    "Mail is stopped. We could not find the records of {domain}.",
  "mailDomains.stoppedMissingOne":
    "Mail is stopped. 1 record is missing where you manage {parent}.",
  "mailDomains.stoppedMissing":
    "Mail is stopped. {count} records are missing where you manage {parent}.",
  "mailDomains.stoppedWrongOne":
    "Mail is stopped. 1 record is wrong where you manage {parent}.",
  "mailDomains.stoppedWrong":
    "Mail is stopped. {count} records are wrong where you manage {parent}.",
  "mailDomains.stoppedBoth":
    "Mail is stopped. {count} records are missing or wrong where you manage {parent}.",
  "mailDomains.endedText":
    "This domain is no longer connected. Mail that bots received stays. To use it again, connect it again.",
  "mailDomains.unknownText": "This domain is not working.",
  "mailDomains.ends": "Ends if records are not found by",
  "mailDomains.looked": "Last checked",
  "mailDomains.records": "Records of {domain}",
  "mailDomains.recordsTitle": "Records",
  "mailDomains.column.type": "Type",
  "mailDomains.column.name": "Name",
  "mailDomains.column.value": "Value",
  "mailDomains.column.status": "Status",
  "mailDomains.priority": "Priority {priority}",
  "mailDomains.for.proof": "Shows that {org} owns the domain",
  "mailDomains.for.receiving": "Lets bots receive mail",
  "mailDomains.for.sending": "Lets bots send mail that is not marked as spam",
  "mailDomains.nameOf": "the name {name}",
  "mailDomains.valueOf": "the value of {name}",
  "mailDomains.found.right": "Correct",
  "mailDomains.found.wrong": "Wrong value",
  "mailDomains.found.absent": "Not found yet",
  "mailDomains.found.unchecked": "Not checked yet",
  "mailDomains.seen":
    "We found {seen}. Replace it with the value above. If both are there, delete the old one.",
  "mailDomains.unseen": "Replace it with the value above.",
  "mailDomains.copyAll": "Copy all",
  "mailDomains.copyHead": "Add these records where you manage {parent}.",
  "mailDomains.copied": "Copied",
  "mailDomains.copyFailed": "Could not copy. Copy the rows one at a time.",
  "mailDomains.check": "Check now",
  "mailDomains.checking": "Checking…",
  "mailDomains.checkedJustNow":
    "The records were just checked. Try again in a minute.",
  "mailDomains.actions": "Actions of {domain}",
  "mailDomains.remove": "Remove domain",
  "mailDomains.removing": "Removing…",
  "mailDomains.removeTitle": "Remove {domain}?",
  "mailDomains.removeBots":
    "These bots can no longer use their address at {domain}:",
  "mailDomains.removeMore": "and {count} more",
  "mailDomains.removeNone": "No bot has an address at {domain}.",
  "mailDomains.removeUnread":
    "Bots with an address at {domain} can no longer use it.",
  "mailDomains.removeKept": "Mail they already received stays.",
  "mailDomains.removeLost":
    "Mail sent to these addresses is lost until you delete the MX record.",
};
