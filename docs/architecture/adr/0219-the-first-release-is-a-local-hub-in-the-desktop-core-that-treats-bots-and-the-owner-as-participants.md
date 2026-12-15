# ADR 0219: The first release is a local hub in the desktop core that treats bots and the owner as participants

> Status: accepted; where a bot's work runs at the PC, a host sandbox
> by default, amended by
> [ADR-0220](./0220-a-bots-work-runs-on-the-host-in-an-os-sandbox-by-default-and-a-container-or-a-microvm-is-a-choice.md); decision 16's sign-in and decision 1's listener for it superseded in
> part by
> [ADR-0222](./0222-a-personal-connector-signs-in-with-the-device-flow-of-a-client-garamsh-registers-and-keeps-its-refresh-token-in-the-keyring.md);
> decision 3's owner signed in to nothing amended in part by
> [ADR-0225](./0225-a-pc-joins-an-organization-as-a-record-of-its-hub-and-shows-it-one-representative-bot.md); a bot's engine, and decision 6's note after the SOUL, amended by
> [ADR-0226](./0226-a-bot-runs-on-the-engine-its-owner-picks-from-the-desktop-cores-catalog-and-a-change-of-engine-carries-the-conversation-by-a-hand-off-file.md);
> decision 6's SOUL kept by the hub and declared inside
> `persona.instructions` superseded by
> [bot ADR 0074](../../../bot/docs/architecture/adr/0074-a-bots-definition-is-its-declaration-alone-soul-instructions-and-harness-configuration-inline-and-every-client-reads-it-from-there.md);
> decision 18's writing by every participant superseded in part by
> [ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md);
> decision 17 superseded by
> [ADR-0320](./0320-an-automation-is-a-resource-with-a-spec-and-a-status-kept-as-a-markdown-file-whose-head-is-the-spec-and-its-signals-come-in-a-cloudevents-envelope.md);
> decision 12's rule 4 and decision 13's bot-to-bot switch superseded by
> [ADR-0321](./0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md)
> Date: 2026-12-10

Drafted for #2343, which reserves no number: 0219 is the next free one
on `dev`.

## Context

The first release is one person on one Linux computer, with no account
and no organization, working with bots as with colleagues: chat, mail,
groups, products, connectors, automations and documents (#2343). The
owner's motto for it is that no line is drawn between bots and people.
Organizations, accounts, the policy service and cluster workspaces come
later, and nothing built now may block them.

What exists today does not carry it:

- **Interface 12 sends a bot nothing and returns no answer.** No route
  of `bot/api/daemon/v1alpha1/` gives a Bot a message or reads a
  result, and a Bot's activity may not hold a message's body or
  result. The inbox `garam-bot send` writes is under the daemon's
  state directory, which the desktop user cannot write.
- **The daemon serves no tool.** It links no tool proxy, so a Bot that
  declares a tool waits (`bot/docs/architecture/runtime.md`). Interface
  1 admits only an `https` tool server with a public-form DNS name.
- **A Bot's home is not built**
  ([bot ADR 0059](../../../bot/docs/architecture/adr/0059-a-bots-home-is-a-volume-of-its-own-holding-its-definition-memory-and-records-and-each-task-works-in-a-git-worktree-inside-it.md)).
  A program in the user's session cannot write a Bot's data volume, and
  `persona.instructions` reaches the harness as its system prompt.
- **The app may hold little.**
  [ADR 0202](./0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md)
  decision 6 forbids a connector's key and any copy of the daemon's
  state outside the process's memory.

## Decision

Everything below is unbuilt when this is written.

### The hub

1. **The hub is Go packages in `garam-desktop/internal/`, run in the
   app's process.** Its store is one SQLite database,
   `$XDG_DATA_HOME/garam/desktop/hub.db` (default
   `~/.local/share/...`), `0600` in a `0700` directory, through
   `modernc.org/sqlite`, which `bot/` already links. It listens on no
   network, but for the redirect of a connector's sign-in. It runs only
   while the app runs.

   | Package | Owns |
   |---|---|
   | `participant/` | participants, groups, creating a bot |
   | `permission/` | the check, grants, limits, the bot-to-bot switch |
   | `message/` | chat, mail, inbox, delivery, wake chains |
   | `product/` | products, processes, items |
   | `document/` | documents |
   | `automation/` | scheduled automations |
   | `connectors/` | connectors and the calls made through them |
   | `bottool/` | the tools a bot calls, dispatched to the domains |
   | `store/` | opening the database and its migrations |

   Layout follows `docs/convention/stack-go.md`: a domain's SQLite code
   is `<domain>/sqlite/`, its daemon code `<domain>/daemon/`, and
   `connectors/` has `mcp/` and `keyring/`. `app/` binds the domains to
   the page.
2. **A domain package holds no type of Wails or of the daemon and no
   path of the operating system,** so the platform or cowork can host
   it later. Only a `<domain>/daemon/` package imports `place/`, and no
   hub package imports `account/`; a test holds both.

### Participants

3. **A participant is one type with a kind, `person` or `bot`.** Chat,
   mail, group membership, leading, owning a process, managing a
   product and writing a document take any participant. Only
   administration screens show the kind. The one person is the owner,
   the local operating-system user, who is not signed in to anything.
4. **An identifier is the GRN identifier rule's** (lowercase letters,
   digits, `-`), starting with a letter and at most 63 characters, so
   a bot's identifier is also its Bot object's name. It is made from
   the display name, suffixed on a collision, never changed and never
   reused. The owner's is `owner`. A GRN is composed from it,
   `grn:local/iam/user/<id>`, `.../iam/bot/<id>` and
   `.../iam/group/<id>`, with `lib/grn`; the store's references hold
   the identifier alone, so joining an organization rewrites no row.
5. **A group has members and exactly one lead,** each a person or a
   bot. A group acts through its lead: chat or mail to a group is to
   its lead, and what a group owns or manages is its lead's.

### A bot

6. **Creating a bot makes a participant and declares a Bot of the same
   name** through `place/`, as the app declares one today. The SOUL is
   text the hub keeps and declares as `persona.instructions`, followed
   by a fixed note telling the bot to keep its memory in
   `/workspace/MEMORY.md` and `/workspace/memory/` and to read it. The
   bot writes those files on its data volume; the hub writes neither
   and reads them only once interface 12 serves a Bot's memory. Bot
   ADR 0059, when built, makes the declared SOUL `SOUL.md` in the
   home. This refines #2343 D7, which has both files on the data
   volume: the SOUL reaches the bot through its declaration, since the
   app cannot write that volume.
7. **A worker is a helper the harness starts inside its bot's
   workspace.** It is no participant and has no authority but the
   bot's.

### The daemon

8. **The hub reaches a bot through interface 12's socket and nothing
   else, and is always the client.** It needs three additive
   capabilities, each decided in `bot/` under its own conventions:
   - giving a Bot a message under a task identifier the hub chooses,
     refused where the identifier is already held;
   - reading a task's end and its result's text, kept while the app is
     closed until the hub has taken it;
   - a Bot's tool calls: the daemon's tool proxy
     (garam-bot#1213) carries each to the hub over the same socket,
     and the hub answers it. The hub is the one tool server a bot of
     the desktop declares.

   The hub declares no tool before the third is served.
9. **The hub gives a bot one task at a time,** so a tool call belongs
   to that bot's running task, and so to its wake chain. Messages wait
   in the hub, in order, while a bot is busy or the daemon unreachable.

Rejected for decision 8:

- **The hub as a controller serving interface 11.** Interface 11 is
  not built, and a controller binding needs an `https` server, a token
  issuer and DPoP, on one computer, for one user.
- **Running `garam-bot send` through `pkexec`.** An administrator
  prompt for each message, and no answer comes back.
- **A tool server the hub serves over `https` on loopback.** Interface
  1 admits neither `localhost` nor an address, and a certificate would
  have to be made and trusted.

### Chat and mail

10. **Chat wakes and mail piles up.** Chat to a bot is one task; chat
    to a person is a desktop notification. Mail goes to the
    recipient's inbox and wakes and notifies nobody; a bot reads its
    inbox by a tool, and its task's input says how much is unread.
11. **A task's result is the reply in the conversation that started
    it.** To a person it notifies. To a bot it is mail and wakes
    nobody; a bot that means to wake another sends chat.

### Permission

12. **One function decides, and its callers know only the interface:**
    `Check(ctx, principal, action, resource, about)` answers `allow`,
    `deny` or `needs-grant`. The actions are `chat.send`, `mail.send`,
    `wake` and `tool.call`. The resource is a recipient or a connector,
    and `about` the context: the message answered, or the item handed
    on and its process. `wake` is the wake that handing on an item
    causes, its resource the receiving participant. For `chat.send`,
    `mail.send` and `wake` the first rule that matches decides:

    | # | Where | Answer |
    |---|---|---|
    | 1 | the principal is the owner | allow |
    | 2 | mail over the sender's limit, or chat or a wake to a bot over its wake chain's | deny |
    | 3 | the recipient is the owner | allow |
    | 4 | both are bots and the bot-to-bot switch is off | deny |
    | 5 | it is the principal's one reply to a message the recipient sent it | allow |
    | 6 | it hands an item from a process the principal owns to the next one, the recipient's | allow |
    | 7 | one of the two leads a group the other is in | allow |
    | 8 | a standing grant covers principal, action and recipient | allow |
    | 9 | otherwise | needs-grant |

    Each message received permits one reply from each of its
    recipients to its sender; a reply is itself a message and permits
    one in turn, so a conversation goes on turn by turn. A task's
    result (decision 11) is not counted as that reply. In rule 6, and
    in decision 15, what a group owns is its lead's. A message or wake
    that needs a grant is held, and the owner approves it once,
    approves it for good, or refuses it. A grant for one action grants
    no other.

    A `tool.call` of a connector is `allow` where the owner has given
    the bot that connector and `needs-grant` otherwise. Such a call is
    not held: it is refused at once with a `needs-grant` reason the bot
    sees, the owner gets a grant request in the inbox, and after a
    grant the bot may call again.
13. **The switch is on by default. The limits are the owner's to
    change:** 30 mails a sender in an hour; a wake chain at most 8
    deep and 32 wakes long. A chain starts at depth 0 with an owner's
    message, an owner's handing on of an item or an automation's
    firing. Each wake has the depth of what caused it plus 1: the
    owner's action wakes at depth 1, and a task at depth n wakes at
    n+1, so a wake that would be at depth 9 is denied. Every wake in
    the chain counts towards the 32, the first included.

### Products

14. **A process is owned by a participant or a group and names the
    processes after it:** none makes it final, one a chain, several a
    branch. A product has processes and one manager, which is required:
    a person, a bot or a group, and a group acts through its lead.
15. **An item is in one process and may have sub-items.** Its process's
    owner hands it to one next process, which moves it, or to several,
    which makes a sub-item in each. An item with sub-items waits until
    each is done, then is handed on or, at a final process, is done.
    Handing on wakes the next owner, or notifies a person; where the
    check holds or denies that wake the item still moves, and waits
    for the owner. No other join exists.

### Connectors, automations, documents

16. **A personal connector is a remote MCP server signed in to by
    OAuth** (authorization code with PKCE, in the system's browser).
    GitHub's official server is first; where a service registers no
    client dynamically, the app ships a registered client identifier.
    Adding a server by hand, with an optional token, is the advanced
    path. Tokens live in the Secret Service keyring and nowhere else,
    and a computer without one gets no connector. The hub calls the
    server itself, so no token reaches the daemon or a workspace.
17. **An automation is a schedule, a bot and a text;** a firing is
    chat from the owner. Firings missed while the app was closed fire
    once at its next start.
    (Superseded by
    [ADR-0320](./0320-an-automation-is-a-resource-with-a-spec-and-a-status-kept-as-a-markdown-file-whose-head-is-the-spec-and-its-signals-come-in-a-cloudevents-envelope.md):
    an automation is a resource with a spec and a status, kept as a
    markdown file beside `hub.db`.)
18. **A document is a title, a description and content in `md`, `html`
    or `txt`.** Every participant reads and writes every document.
    HTML is shown in a sandboxed frame with no script, no bound method
    and no remote load, since a bot may have written it.

### Data

| Record | Holds |
|---|---|
| participant | identifier, kind, name, role, SOUL |
| group | identifier, name, lead, members |
| message | chat or mail, sender, recipient, group, body, replied-to, chain, held, pending, delivered or read |
| chain | what started it, its wake count |
| task | its message or item, bot, chain, depth, state |
| grant | principal, action, resource |
| grant request | principal, action, resource, state |
| product | name, manager |
| process | product, name, owner, next processes |
| item | product, process, parent item, title, content, state |
| document | title, description, content, format, author |
| automation | bot, schedule, text, last firing |
| connector | name, server URL, keyring reference, bots given it |

### What it narrows and defers

| Decision | In the first release |
|---|---|
| [ADR 0202](./0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md) decision 6 | **Superseded in part:** the hub keeps its own records, results of tasks among them, and a connector's token in the keyring. The page still holds nothing, and the app no bot's token and no key of the place's connector |
| [ADR 0130](./0130-the-policy-engine-is-a-rust-service-deciding-cedar-policies-behind-an-authzen-shaped-grpc-contract.md), the policy engine | Stands for the platform; the desktop does not run it. It can later answer behind decision 12's interface |
| [ADR 0215](./0215-cowork-is-members-documents-and-mentions-and-a-mention-is-the-only-call.md), cowork | Stands; the hub is not cowork and shares no record with it |
| [bot ADR 0038](../../../bot/docs/architecture/adr/0038-garam-brokers-external-apps-through-one-official-app-per-service-scopes-in-garam-iam-and-short-narrowed-tokens.md), apps' tokens | Stays the organization's path; personal connectors are decision 16's |
| Bot ADR 0059, a Bot's home | Deferred: the home's repository, worktrees, the `Task` lifetime and the memory routes. Kept: the file names, a definition that comes from the declaration, and a memory the bot writes |

The platform's message queue stays what organizations will use, and
the module `connector/` keeps its name.

## Consequences

- No chat is answered until `bot/` serves the first two capabilities of
  decision 8, and no bot sends anything of its own, hands an item on or
  uses a connector until it serves the third.
- A bot reaches a model only with the owner's login at the place and a
  workspace network
  ([bot ADR 0058](../../../bot/docs/architecture/adr/0058-the-places-claude-login-is-signed-in-through-the-daemon-and-kept-outside-every-workspace.md)),
  which the packaged install has to set up. A connector needs no
  workspace network, since the hub makes the calls.
- A closed app delivers no message, fires no automation and answers no
  tool call.
- Whoever acts as the local user reads the database and the keyring;
  that user is the trust boundary.
- Moving to an organization composes real GRNs, and replaces the
  permission check's implementation without changing its callers.

## Signs the decision was wrong

- Bots are expected to work while the app is closed, so the hub needs a
  process of its own.
- Owners approve held messages all day, or switch the checks off.
- One task at a time leaves a bot's mail waiting behind long work.
- The platform or cowork cannot host a domain package without
  rewriting its types.
