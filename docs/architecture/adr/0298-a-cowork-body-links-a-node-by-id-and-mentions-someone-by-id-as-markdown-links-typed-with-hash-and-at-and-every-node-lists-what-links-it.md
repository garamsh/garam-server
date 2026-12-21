# ADR 0298: A Cowork body links a node by its ID and mentions someone by theirs as markdown links typed with `#` and `@`, and every node lists what links it

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (the index over the body; the link forms stand)
> Date: 2026-12-14

Drafted for #2887, under #2460 and the owner's mockup 14 (screens
`07-chat-room-meeting` and `09`). It extends
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md),
and amends decision 5 of
[ADR-0293](./0293-a-cowork-chat-room-holds-people-and-bots-and-its-meetings-keep-their-notes-in-a-meeting-page-whose-action-items-are-to-dos.md).

## Context

Mockup 14 decides that in every Cowork editor and composer `#` links a
page and `@` mentions a person or a bot, that `# ` at the start of a
line stays a markdown heading, and that every page lists what
references it. Bots read a body as text, so a reference has to be text
a bot can read without the app. ADR-0293's room composer wrote a link
as `[[path]]` and a mention as `@name` with the spaces taken out: a
path changes when a node is renamed or moved, which leaves the link
pointing nowhere, and a name is neither unique nor stable.

## Decision

1. **A reference is a markdown link to an ID.** A node is linked as
   `[name](node:<id>)`, someone as `[@name](person:<id>)`: a node's ID,
   and a member's or a bot's GRN in an organization or a participant's
   ID on the PC. The name is what the link said when it was written;
   `[`, `]` and line breaks are left out of it. A link survives a
   rename or a move, a bot reads the name and the ID as plain text, and
   the format is the same in both stores, kept in `reference.go` of
   each `document` package and in `lib/design`'s `references.ts`.
2. **The editors write them.** A shared textarea in `lib/design` opens a
   picker when `#` or `@` is typed after the start of the text, a space
   or a bracket: `#` offers the tree's nodes but drawers, the trash and
   the node itself; `@` the space's people and bots. Arrows move in it,
   Enter or Tab puts the choice, Escape closes it. A `#` at the start of
   a line opens the picker only once a letter follows it, so `# ` stays
   a heading. The desktop's page body, room composer and meeting notes
   and the web console's body dialog use it.
3. **The readers draw them as chips.** A node link is `# name`, named as
   the tree names the node now, and opens it; a mention is `@name`,
   named as the space names them now. A link whose node or person is not
   known keeps the name written. Any other `node:` or `person:` text is
   left as text.
4. **Every node but a drawer lists what links it** ("Referenced in"):
   the nodes outside the trash and the bots' memory whose body links it,
   by path, without their bodies, the node itself left out, at most 200
   (`GET /v1/orgs/{org}/cowork/nodes/{node}/backlinks`,
   `iam:document.read`). On the platform the nodes a body links are an
   expression index, `cowork_node_links(body)` under GIN (migration
   `000128`), so the read touches only the bodies that link the node; on
   the PC the store walks the tree, as its search does.
5. **An action item is linked by its ID.** A meeting's notes take
   `- [ ] [name](node:<id>)` for a new to-do, in place of ADR-0293's
   `- [ ] [[path]]`; lines already written stay as they are.
6. **Who `@` offers is the space's people.** In an organization they are
   its members and its active registered bots, the list a schedule's
   attendees are picked from (ADR-0294); on the PC, its participants. A
   room's composer adds the room's members where they are not among
   them.

## Consequences

- A mention is text and nothing more: it neither notifies the person
  nor wakes the bot. That comes with the bots' wake events and the
  Inbox's notifications.
- A link copied into another space names a node that space does not
  hold, and is drawn with the name it was written with.
- A body edited outside the editors may write the links by hand; they
  count the same.
- `[[path]]` links written before this decision are not drawn as chips
  and are not backlinks.
