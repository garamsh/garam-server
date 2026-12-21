# ADR 0291: The desktop Cowork is a node tree in the column, with pins on top and the memory and trash below, and a drawer shown as cards, a table, a board or a calendar

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decisions 6 and 7: the type picker and a drawer's views)
> Date: 2026-12-13

Drafted for #2883, under #2460 and the owner's mockup 14 (screens `03`,
`05`, `06` and `08`). It puts on screen the personal Cowork of
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
and the organization's of
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md),
inside the shell of
[ADR-0261](./0261-the-desktop-shell-is-a-rail-of-spaces-a-drill-down-list-column-a-tab-bar-and-a-floating-chat-dock.md)
as ADR-0264 placed the lists, replacing none of them.

## Context

Mockup 14 gives every space a Cowork: a tree of nodes in the column,
the space's top drawer as its home with the person's schedule and
to-dos above, a `+` that asks for a type with the drawer's default
first, a drawer opened in one of its four views, pinned nodes above
the tree and the bots' memory and the trash below it, and one label
saying where the space keeps it. The organization's platform answers
its nodes a drawer at a time (`GET /v1/orgs/{org}/cowork/nodes`) and
has no pins; pins and a tree route for the organization are separate
work not yet on `dev`.

## Decision

1. **Cowork is a menu of every space,** after Chat: You has Chat,
   Cowork, Documents, Bots and Inbox; an organization has Chat, Cowork,
   Documents, Products, Bots, People and, for an administrator, Admin.
   Its tree is the column's list, placed there as ADR-0264 places the
   others.
2. **The page asks one interface of both spaces** (`CoworkSpace` in
   `frontend/src/cowork.ts`): the personal one through `CoworkService`
   over the files of ADR-0290, the organization's through
   `OrgCoworkService` (`internal/app/cowork.go`), which calls the
   platform through the account's client
   (`internal/account/cowork.go`). Both answer the same node type.
3. **The tree is read whole.** The personal store walks its folders
   (`Tree`); for an organization the core walks the drawers through the
   list route, page by page, until a tree route exists. The trash and
   the memory are read only when opened.
4. **Pins are this PC's, for every space,** kept in
   `cowork-pins.json` beside `hub.db` as each space's node IDs in the
   order pinned. They are not a node property, so pinning writes no
   version, and an organization's pins stay on the PC that made them
   until the platform keeps pins.
5. **A row's `+` and `⋯` show on hover or focus, and always on the
   selected row,** so touch reaches them by selecting. `+` is on
   drawers alone; `⋯` pins or unpins, renames (a move within its
   drawer) and moves to the trash. A new node at the top is the tree's
   last row, and an empty drawer offers its first item.
6. **The type picker lists the drawer's default first,** marked as such,
   and offers no drawer where it would nest past three.
7. **A drawer is shown in the view it keeps:** cards (the `list` view),
   a table of its fields, a board by its first select field (by type
   where it has none), or a calendar as days by its first date field.
   Choosing one writes the drawer's view; the top drawer, which is no
   node, keeps its view on the screen.
8. **The home's schedule and to-dos** are the space's schedule and to-do
   nodes, the earliest date among their properties first, three of
   each.
9. **One label per space says where it is kept:** this PC for You, the
   organization's server for an organization.

## Consequences

- An organization's tree costs one request per drawer until the
  platform answers the tree in one.
- Moving pins to the platform changes the organization's half of
  decision 4 only; the page's interface stays.
- The views read what a drawer's fields say; a drawer with no select or
  date field shows its board by type and its calendar undated.
