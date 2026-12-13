# UI words

The words the web applications show for what garam's code, API and
documents call by other names, and the words a bot's state is shown in.

**The glossary is built in part.** The bot state words below are on the
console's bot list and detail, as are "Setup on its place" and
"Connection" there, and the Places, Bots, App access and Audit
log words on its menu, its settings navigation and the pages they name
(ADR-0204). A screen takes the other words when it
is rebuilt; until then it shows the word it showed before.

## Screen words

| Internal word | Screen word |
|---|---|
| Agent | Bot ([ADR-0179](./adr/0179-garam-renames-agent-to-bot-and-agent-means-the-harness.md)) |
| Operator | Cluster |
| Host | PC |
| Operators and Hosts pages | Places |
| Supervisor | Not shown; "runs on <place>" |
| Enrollment, approval | Join request; Approve is "Let it join", Withdraw is "Cancel" |
| Activation | Not shown |
| Provisioning state | Setup on its place |
| Runtime state | Connection |
| GRN | ID, in the detail side panel, with a copy control |
| Controller binding | Not shown; "Connected to garam" |
| Namespace | Not shown |
| Consents | App access |
| Policy | Permission rule |
| Audit | Audit log |
| Delegation | Not shown; "Run by <org>" where another organization runs the place |
| Installation | App |
| Instance | Place |
| Replacing a host | Move to another PC |
| Standalone host | PC; a bot "Joined from the PC <name>" |
| Bot hosting | Can run bots |
| Mail, a message that wakes nobody | Message; the desktop's screens never say "mail" ([ADR-0289](./adr/0289-the-desktop-inbox-holds-messages-in-a-thread-for-each-counterpart-and-notifications-and-chat-lists-only-the-bots-i-run.md)) |
| Mailbox | Inbox |

## Bot state

`lib/design/src/lib/bot-status.ts` is authoritative for the word and
colour of each state a bot is shown in. Which state a bot is in is the
console's derivation. An agent record's is from its two reports
(`platform-web/src/app/console/_components/agent-status.ts`); a
declared bot's, on its place's page, is from garam's availability
judgement and the place's report
(`platform-web/src/app/console/orgs/[org]/apps/[app]/[instance]/_components/declared-bot-state.ts`),
which alone derives "Place offline", "Stopped" and "No report yet" as
states.

A bot's list row and its page's Status card say the same one sentence
under the state (`botSentence` in `agent-status.ts`), naming the place
and never the bot.
