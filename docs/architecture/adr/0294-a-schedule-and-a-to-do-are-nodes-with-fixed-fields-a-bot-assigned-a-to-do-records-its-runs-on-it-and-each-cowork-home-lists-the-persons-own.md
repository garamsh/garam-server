# ADR 0294: A schedule and a to-do are nodes with fixed fields, a bot assigned a to-do records its runs on it, and each Cowork home lists the person's own

> Status: accepted; superseded in part by
> [ADR-0336](./0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md)
> (decision 2's "accountable is never a bot" and its default; the
> fields, the runs, mine and the views stand); and by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decisions 1 to 3: schedule and to-do as types with columns)
> Date: 2026-12-13

Drafted for #2886, under #2460 and the owner's mockup 14 (screens `03`,
`06` and `08`). It gives the `schedule` and `todo` node types of
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
the fields their type promises, and replaces how the homes of
[ADR-0291](./0291-the-desktop-cowork-is-a-node-tree-in-the-column-with-pins-on-top-and-the-memory-and-trash-below-and-a-drawer-shown-as-cards-a-table-a-board-or-a-calendar.md)
and
[ADR-0288](./0288-an-organization-pins-cowork-nodes-reads-its-whole-tree-at-once-and-the-web-console-draws-its-cowork.md)
find the person's schedule and to-dos.

## Context

Until now a schedule and a to-do were typed nodes whose only fields
were their drawer's: nothing said when a schedule was, who attended,
who was doing a to-do or whether it was done. The desktop home guessed
from the earliest date among a node's properties and listed the whole
space's nodes, not the person's; the web home listed neither. Mockup 14
shows 내 일정 with a weekday and time, 내 할 일 with who or what it
waits on, and a drawer of either as a table with 날짜, 참석자 and 상태
columns. Bots work on to-dos, and the owner wants a person to stay
answerable for what a bot was given.

## Decision

1. **A schedule's fields are fixed:** a start instant, an optional end
   not before it, its attendees (members or bots of the space, by the
   ID its nodes name them by: a GRN on the platform, a participant ID
   on the PC; at most 50, each once) and an optional room, the ID of a
   chat room node of the same Cowork outside the trash and the memory.
   A schedule made with none starts at the next whole hour with nobody
   attending.
2. **A to-do's fields are fixed:** an optional assignee (a person or a
   bot), the person accountable, a status (`planned`, `doing`,
   `waiting`, `done`; `planned` where none is named) and an optional
   due day (`YYYY-MM-DD`). Accountable is never a bot: where a write
   names none it is the assignee where that is a person, else the
   writer, so a to-do given to a bot keeps a person answerable.
3. **The fields sit beside the drawer's properties, not among them:**
   `schedule` and `todo` columns of `cowork_nodes` and its versions on
   the platform (migration `000126`, existing nodes filled from their
   creation), `schedule:` and `todo:` lines of a node file's head on
   the PC. Each is set on a node of its type and on no other. A write
   replaces the fields whole, like a drawer; a write that changes
   neither them nor anything else is refused as no change.
4. **A bot records its runs on the to-do assigned to it:** each run is
   the bot, when, `done` or `failed` and an optional note of up to 1000
   characters, the latest 50 kept. Only the assignee bot records one
   (`POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/runs`
   with the bot's credential, a version of kind `run` by the bot); a
   person's write keeps the runs as they are. The desktop store answers
   the same rule; what calls it on the PC comes with the bots' Cowork
   tools.
5. **Mine is fixed per space.** In an organization, my schedule is the
   schedules I attend, or that I wrote with nobody attending, not over
   yet, the earliest first; my to-dos are those not done that I am
   assigned or accountable for, the nearest due first, the undated
   last (`GET /v1/orgs/{org}/cowork/my-schedule` and `/my-todos`, 50
   each). On the PC every schedule and to-do is the owner's, so mine is
   all of them by the same order.
6. **Both homes show 내 일정 · 내 할 일 from those reads,** three of
   each: a schedule by weekday and time and its drawer, a to-do by its
   due day and, while it is doing or waiting, its status, else its
   assignee (You for the reader). This replaces ADR-0291 decision 8.
7. **The views read the fixed fields first:** a table of a drawer that
   holds schedules or to-dos adds their columns (time, attendees,
   room; assignee, status, due) before the drawer's fields; a board
   with no select field lays to-dos out by status and the rest by type;
   a calendar places a schedule by its start and a to-do by its due
   day, anything else by the drawer's first date field. The web console
   gains the board and the calendar beside cards and the table. This
   amends ADR-0291 decision 7.
8. **A node's screen shows and changes the fields:** start, end,
   attendees and room; assignee, the accountable person, status and due
   day, a Mark done, and the runs. Attendees and assignees are picked
   from the organization's members and active registered bots, or the
   PC's participants.

## Consequences

- A drawer field named like a fixed one stays the drawer's; the two do
  not merge.
- The home's reads are two indexed queries, not a walk of the tree.
- A schedule's time is stored as an instant and shown in the reader's
  zone; a due day has no zone.
- An attendee or assignee who leaves the organization stays named by
  their GRN until someone changes the node.
