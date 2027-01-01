// The words of a bot's mail (ADR-0476), in English. Merged into `en` in
// en.ts.
export const botMailEn = {
  "botMail.title": "Mail",
  "botMail.unread": "garam could not read this bot’s mail settings. Try again.",
  "botMail.on": "On",
  "botMail.off": "Off",
  "botMail.noDomain": "No domain is ready for bot mail.",
  "botMail.openConnectors": "Open Connectors",
  "botMail.askAdmin":
    "You can turn this on once an administrator connects a company domain.",
  "botMail.name": "Address name",
  "botMail.domain": "Domain",
  "botMail.address": "Address",
  "botMail.nameHint": "Lowercase letters, numbers, dots and hyphens",
  "botMail.addressDown":
    "{address} doesn’t work now. Only if its domain was removed, give the bot another address.",
  "botMail.sending": "Sending",
  "botMail.alwaysAsks":
    "Work that starts from outside mail always asks before sending to someone else, when the reply address differs from the sender, or with an attachment.",
  "botMail.asked": "{name} is asked before mail that waits is sent.",
  "botMail.nobody":
    "Nobody is asked for this bot, so mail can’t be turned on. Choose who its asks go to first.",
  "botMail.nobodyReads": "Nobody is responsible for this mail.",
  "botMail.readers": "Who else can read this mail",
  "botMail.onlyOne": "Only {name} can read it",
  "botMail.noReaders": "Nobody else",
  "botMail.addReader": "Add a reader",
  "botMail.add": "Add",
  "botMail.removeReader": "Remove {name}",
  "botMail.search": "Search people and teams",
  "botMail.noneFound": "No one found",
  "botMail.people": "People",
  "botMail.teams": "Teams",
  "botMail.choicesUnread": "garam could not read who can be added. Try again.",
  "botMail.whenOff":
    "While this is off, new mail is not kept and nothing is sent. Earlier mail stays.",
  "botMail.problem.changed":
    "Someone else changed these settings. Reload, then change them again.",
  "botMail.problem.name":
    "Use up to 40 lowercase letters, numbers, dots and hyphens. A dot can’t be first, last or doubled.",
  "botMail.problem.nameReserved": "This name is reserved. Choose another.",
  "botMail.problem.nameUsed": "This name was already used. Choose another.",
  "botMail.problem.keepsAddress":
    "The bot keeps {address} while its domain can come back. Check the domain’s records in Connectors.",
  "botMail.problem.addressNeeded": "Give the bot an address.",
  "botMail.problem.domain":
    "This domain can’t receive mail now. Choose another, or check its records in Connectors.",
  "botMail.problem.nobody": "Choose who this bot’s asks go to first.",
  "botMail.problem.reader":
    "Someone in the list left or was suspended. Remove them, then save again.",
  "botMail.unowned.title": "Mail nobody is responsible for",
  "botMail.unowned.subject": "the mail nobody is responsible for",
  "botMail.unowned.hint":
    "The person who was responsible left. Nobody reads this mail until you choose someone.",
  "botMail.unowned.choose": "Choose a person",
  "botMail.unowned.chooseFor": "Who is responsible for {name}’s mail",
} as const;
