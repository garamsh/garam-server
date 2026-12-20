# ADR 0295: A bot finds, acts, wakes and remembers in Cowork through typed tools

> Status: accepted; superseded in part by
> [ADR-0336](./0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md)
> (decision 6, whose premise that a bot is never accountable no longer
> holds; the tools and the other decisions stand);
> superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decisions 3 and 4: the bot's documents permit is the worker role,
> and the owner reads memory by `iam:bot.watch` through the bot-owner role)
> Date: 2026-12-13

Drafted for #2889, under #2460. It extends
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md),
whose bots' memory waited for this route (ADR-0287 decision 5), and
follows
[ADR-0275](./0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)
in how a registered bot reaches the platform as itself. It amends
[ADR-0294](./0294-a-schedule-and-a-to-do-are-nodes-with-fixed-fields-a-bot-assigned-a-to-do-records-its-runs-on-it-and-each-cowork-home-lists-the-persons-own.md)
decision 2 for a to-do a bot writes.

## Context

Cowork is where people and bots work together, but no bot could reach
it: the hub served documents, products and orders, and no Cowork tool;
the platform's Cowork routes took a member's session only; the bots'
memory was a reserved drawer nobody wrote. A bot that is only told by
chat what to do cannot find the page it needs, follow what links it,
keep a meeting's notes or know that a to-do was given to it.

The two stores differ in who a bot is. On the platform a registered bot
holds its own credential and a GRN; on this PC the owner's bots are
participants of the hub, with an identifier and the PC's rules. The node
rules are the same in both (ADR-0290 copies them).

## Decision

1. **The hub serves fifteen Cowork tools to every bot, each in its own
   Cowork.** A bot of the owner's works in the personal Cowork on this
   PC; a bot registered with an organization works in that
   organization's Cowork on the platform, with its own credential. The
   tools are the same in both:
   - find: `find_in_cowork` (a search under a drawer, or what a drawer
     holds) and `read_node` (a node with its properties, its links, its
     backlinks and what a drawer holds; with `follow`, the first five
     linked and linking nodes' bodies, each cut at 2000 characters),
     both answered as markdown;
   - act: `create_page`, `edit_node` (a body merged over the version
     read, properties merged with what the node holds),
     `schedule_meeting` (its start, end and attendees, ADR-0294's
     fields; without a start, a property's time of day),
     `add_todo` (its assignee and due day), `assign_todo` (sets the
     assignee and a person field, the drawer's first where unnamed;
     `me` is the bot), `finish_todo` (sets the status done and ticks
     the first checkbox field, else picks the done option of the first
     select field that has one, else ticks the body's checklist), `write_meeting_notes` (adds to a `## Notes`
     section) and `post_in_room` (adds a line mentioning the bot);
   - memory: `recall`, `read_memory`, `remember`, `revise_memory` and
     `forget`.
   The typed tools write a node of their type through the one node API,
   so a chat room, a schedule and a to-do are written the same way
   whatever view their own work gives them.
2. **A body refers by markdown links.** `[name](node:<id>)` links a node
   and `[@name](person:<id>)` mentions someone: a GRN in an
   organization, a participant identifier on this PC. A node's backlinks
   are the nodes outside the trash and the memory whose body holds
   `(node:<id>)`, read by `listCoworkBacklinks` on the platform and by a
   walk of the tree on this PC. The editor's chips (#2887) write the
   same form.
3. **What a bot may do is the store's own rule.** On the platform the
   Cowork's list, read, create, change, search and tree routes take a
   registered bot's credential, and a system policy (`bot-cowork-work`)
   permits the `Iam::Bot` principal `document.read` and
   `document.write` and not `document.manage`; an organization narrows
   it with a forbid, and moving, trashing and deleting stay members'. On
   this PC the owner's bots read and write the tree as themselves, but
   not the trash's nodes or another bot's memory. Either way the bot is
   the version's editor, and the tool's use is kept on its task.
4. **Each bot has its own drawer in the memory,** `.memory/<slug>` on
   the platform and `.memory/<participant id>` on this PC, made the
   first time it is reached. Only the bot writes it; the bot and its
   owner read it, and on the platform the owner reads it through the
   same routes with their session. Nobody else reaches it, and a node of
   it answers as one that does not exist. Forgetting deletes for good:
   the memory has no trash. The platform serves it as
   `listCoworkMemory` and `rememberCowork` at `memory/{bot}` and
   `getCoworkMemory`, `changeCoworkMemory` and `forgetCoworkMemory` at
   `memory/{bot}/{node}`; the members' tree, search and backlinks still
   leave the memory out.
5. **A node wakes the bots it newly calls on, never its writer.** A
   write calls on whom its body newly mentions (`mentioned`) and, for a
   to-do or a meeting, whom its properties, a meeting's attendees or a
   to-do's assignee newly name (`assigned`); a meeting calls on those
   it names when its schedule's start comes, or, for a node written
   before ADR-0294's fields, its earliest RFC 3339 property with a time
   of day (`starts`). On the platform the bot is
   mailed through its registration, from the writer, as an item's move
   wakes its owner (ADR-0275); a meeting's wakes are planned in
   `cowork_wakes` at each write (migration 000127) and taken every 30
   seconds by whichever platform process takes them first, sent only
   where the meeting still starts then and still names the bot. On this
   PC a bot's write wakes by the bot's own chat in its task, the owner's
   by the owner's chat, and a sweep of the tree every 30 seconds wakes a
   meeting's bots by the owner's chat as an automation fires; a meeting
   that started while the app was closed wakes nobody late. A chat the
   PC's rules refuse or hold wakes nobody, and the write stands.
6. **A bot's owner answers for the to-do the bot writes.** Where a
   bot's write of a to-do names no one accountable, the person is the
   bot's owner, not the writer as ADR-0294 decision 2 has it, since a
   bot is never accountable: on the platform the member its
   registration names, on this PC the owner. A person the bot names
   stays.

## Consequences

- A bot finds, reads and writes Cowork with the same fifteen tools in
  either store, and its owner sees what it keeps in its memory.
- Six routes join the API; the CLI derives a command for each, and the
  three that write are left out of the feed, as the Cowork's are.
- A registered bot reaches the Cowork with no member's session, so an
  organization that wants its bots out of it writes a forbid.
- The chat room, schedule and to-do work (#2885, #2886) can give these
  node types their own fields and views without changing the tools,
  which write properties the drawer checks.
- The PC keeps nothing of the meetings it woke, so a meeting moved back
  into the window of one sweep is woken again.

## Signs the decision was wrong

- Bots post in rooms or write notes in a form the room's or the
  meeting's own view cannot read, and the views need their own write
  path that the generic node API does not give.
- Organizations forbid their bots the Cowork as a rule, or owners want a
  bot's memory hidden from them, or shared with other members.
- Wakes are too many (a bot woken by every assignment in a busy drawer)
  or too late (meetings missed while the PC was closed), so the wake
  needs a subscription or a queue the bot reads instead.
