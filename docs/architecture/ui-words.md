# UI words

The words the web applications show for what garam's code, API and
documents call by other names, and the words a bot's state is shown in.

**The glossary is built in part.** The bot state words below are on the
console's bot list and detail, as are "Setup on its cluster" and
"Connection" there, and the Connectors, Bots and Access log words on its
menu, its settings navigation and the pages they name (ADR-0204). A
screen takes the other words when it is rebuilt; until then it shows the
word it showed before.

## Screen words

| Internal word | Screen word |
|---|---|
| Agent (the console's code, until #2460) | Bot ([ADR-0179](./adr/0179-garam-renames-agent-to-bot-and-agent-means-the-harness.md)) |
| Operator | Cluster |
| Host | PC |
| Operators and Hosts pages | Bot clusters, a group of Connectors |
| Supervisor | Not shown; "runs on <cluster>" |
| Enrollment, approval | Join request; Approve is "Let it join", Withdraw is "Cancel" |
| Activation | Not shown |
| Provisioning state | Setup on its cluster |
| Runtime state | Connection |
| GRN | ID, in the detail side panel, with a copy control |
| Controller binding | Not shown; "Connected to garam" |
| Namespace | Not shown |
| Policy | Permission rule |
| Audit | Access log |
| Delegation | Not shown; "Run by <org>" where another organization runs the place |
| App, installation, connection | Connector; a connected account is a service ([ADR-0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md)) |
| The app `garam-bot-connector` | Connector program |
| Instance | Cluster |
| Replacing a host | Move to another PC |
| Standalone host | PC; a bot "Joined from the PC <name>" |
| Bot hosting | Can run bots |
| Mail, a message that wakes nobody | Message; the desktop's screens never say "mail" ([ADR-0289](./adr/0289-the-desktop-inbox-holds-messages-in-a-thread-for-each-counterpart-and-notifications-and-chat-lists-only-the-bots-i-run.md)) |
| Mailbox | Inbox |
| Cowork node, drawer | Page |
| Sheet (what a page says of the pages in it) | Not shown; "Properties" and its views |
| `listedOnly` share list | "Only those listed here" |
| Share role `view`, `comment`, `edit`, `manage` | View, Comment, Edit, Manage |
| Publication | Public link |
| Task stage `yours`, `delivered`, `doing`, `waiting`, `done` | Your turn, Delivered, In progress, Waiting, Done |
| Deferring a task, ending the deferral | Later, Bring back |
| Task notice | Notifications, beside Tasks in the Inbox |

The menu says "Connectors" ("커넥터") and its screen has three
groups, "Services" ("서비스"), "Bot clusters" ("봇 클러스터") and "Mail
domains" ("메일 도메인"). "Bot clusters" is so named that it is not taken
for another product's cluster; a sentence that is clear without it says
"cluster". "App" ("앱") means the program
on a desktop or a phone, and, seen from the console, the side a person
works in
([ADR-0466](./adr/0466-the-screens-that-manage-an-organization-are-the-garam-console-a-menu-apart-from-the-work-apps.md));
the API's paths and the code keep `app`, `installation` and
`connection`.

## Keeping it short

A screen says each thing once and briefly ([ADR-0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)), in both
message catalogues (`platform-web/src/lib/messages/*.en.ts` and
`*.ko.ts`):

- **An empty part is left out, or said in one short line,** such as
  "No bot yet.", and never repeats what another part of the same screen
  says. A part whose read was refused or not answered is still said.
- **A description sits under a title only where the title alone does
  not say what the page is for,** and is one sentence.
- **The next step comes first:** where a screen leads somewhere, its
  button stands before any sentence about it.
- **What few people change is folded** under a heading that names it,
  with its default kept until it is opened. No fold is called
  "Advanced": what has no place on a screen is left off it
  ([ADR-0405](./adr/0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md)).
- **One piece of information is shown on one screen,** the one where it
  is used.

## Bot state

`lib/design/src/lib/bot-status.ts` is authoritative for the word and
colour of each state a bot is shown in. Which state a bot is in is the
console's derivation. A bot record's is from its two reports
(`platform-web/src/app/console/_components/agent-status.ts`); a
declared bot's, on its place's page, the Bots list, its profile and its
own page, is from garam's availability judgement and the place's report
(`platform-web/src/app/console/orgs/[org]/connectors/services/[app]/[instance]/_components/declared-bot-state.ts`),
which alone derives "Place offline", "Stopped", "No report yet" and
"Setup applied" as states. "Setup applied" is a place's report saying it
applied the setup now declared while nothing says yet whether the bot
can take a message. There the `Running` condition of the Bot in the
place's report says it where it is of the reported object's generation:
"Working", or on False "Starting", "Setup failed" or "Not responding" by
its reason, whose own words are only in the page's folded details.
A bot someone stopped (`Paused`) is "Stopped" and no fault: the sentence
says that someone stopped it and that messages wait until it is started
again.

A bot's list row and its page's Status card say the same one sentence
under the state (`botSentence` in `agent-status.ts`), naming the place
and never the bot.
