# ADR 0288: An organization pins Cowork nodes, reads its whole tree at once, and the web console draws its Cowork

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (the whole tree read by path, now by opening titles up to its 2,000
> and the rest by children; pins stand)
> Date: 2026-12-13

Drafted for #2884, under #2460 and the owner's mockup 14 (screens `06`
and `08`). It extends
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and replaces none of it.

## Context

Mockup 14 draws an organization's Cowork in the list column: the nodes
its members pinned on top, then the whole tree of drawers, opened down
to the node on screen, and the bots' memory and the trash at the
bottom. ADR-0287 lists one drawer at a time, so the column would read
once per drawer, and it keeps no pins.

## Decision

1. **A pin is the organization's, not a member's, and not a version.**
   `cowork_pins` keeps a pinned node with when it was pinned, and goes
   with the node and with the organization. `pinCoworkNode` (`PUT`) and
   `unpinCoworkNode` (`DELETE`) at `nodes/{node}/pin` need
   `iam:document.write`; a reserved node or one in the trash is refused,
   and so is a 21st pin. `listCoworkPins` at `pins` answers the pinned
   nodes outside the trash, first pinned first.
2. **The tree is one read.** `getCoworkTree` at `tree` answers every
   node by path, without bodies, the two reserved drawers included and
   what they hold left out, at most 2000. Both reads need
   `iam:document.read`.
3. **The web console draws Cowork as mockup 14 does.** Cowork is an
   entry of an organization's menu after Chat, beside Documents until
   #2890. Its list column says where the Cowork is stored, then the
   pins, the tree under the organization's name, "New" at its end, and
   the bots' memory and the trash at the bottom. The memory is named but
   not a link, since members do not read it. A row shows `+` (a
   drawer's) and `⋯` (rename, pin or unpin, move to the trash) on hover
   or focus, and always on the row on screen, and only to a caller who
   may write.
4. **The home is the root drawer.** Opening Cowork shows the top's
   nodes as cards or a table, chosen by `?view=`; a drawer adds a path
   above it and how many items it holds, its new items' type and its
   depth, and an empty one offers its first item. The trash lists what
   it holds with the drawer each came from, to restore or delete for
   good. Any other node shows its body, edited over the version it was
   drawn from, or its file to download.

## Consequences

- The column reads the tree and the pins once per page, so a Cowork of
  more than 2000 nodes shows only its first 2000 by path in the column;
  a drawer's page still lists all it holds, 200 to a page.
- My schedule and my to-dos on the home, and the board and calendar
  views, come with #2886; the chat room with #2885.
- A pin is not in the organization's feed, as no change to a node is.
