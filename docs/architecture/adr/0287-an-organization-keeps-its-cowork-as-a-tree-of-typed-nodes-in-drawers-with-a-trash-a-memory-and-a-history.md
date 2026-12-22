# ADR 0287: An organization keeps its Cowork as a tree of typed nodes in drawers, with a trash, a memory and a history

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decisions 2 to 5, 7 and 10's paths: typed nodes, unique paths,
> drawers three deep, the drawer as schema, the trash as a drawer and
> search by name) and by
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (decision 8's 8 MiB, `cowork_files` and a file's share of the 1 GiB)
> Date: 2026-12-13

Drafted for #2881, under #2460 and the owner's mockup 14 (screens `06`
and `08`). It extends
[ADR-0277](./0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
beside its documents and replaces none of it yet: #2890 retires the
documents and their folders once the screens read nodes.

## Context

Mockup 14 turns an organization's documents into its Cowork: one tree
of nodes of seven types, where a drawer is both a folder and a small
database that gives what it holds its fields, its default type and its
template. Bots keep a memory in the same tree, deleted nodes wait in a
trash, and every node has a history. The documents of ADR-0277 have a
flat list of folders, four formats and no properties, so they cannot
carry this model without changing what every one of their callers reads.

## Decision

1. **Nodes extend `internal/document`; they do not replace it.** A node
   is kept in `cowork_nodes` beside `org_documents`, by the same store,
   so the body of a page or a canvas is merged with the same rebase and a
   canvas is checked by the same parser. The documents API stays until
   #2890.
2. **A node is a typed body with properties at a path.** Its type is one
   of `drawer`, `page`, `chat_room`, `schedule`, `todo`, `file` and
   `canvas`, fixed when it is made. Its path is the names of the drawers
   above it and its own name joined by `/`, unique in the organization,
   so a rename is a move. A name is 1 to 100 characters, holds no `/`,
   tab or line break and does not start with `.`. A body is markdown up
   to 128 KiB, a canvas body is `garam-canvas 1` and a file keeps no
   body. Every row is deleted with its organization.
3. **Only a drawer holds nodes, and drawers nest three deep.** A drawer
   at the top is at depth 1, and none is made or moved below depth 3.
4. **A drawer is a schema.** It names up to 30 fields, each `text`,
   `number`, `date`, `person`, `select` (with its options) or
   `checkbox`; a default type and a template for a new node; and a view
   (`list`, `table`, `board` or `calendar`). A node's properties name
   only its drawer's fields and hold what each field takes, or the node
   is refused. A node at the top has no properties. When a drawer's
   fields change, or a node moves to another drawer, the values the
   fields no longer take are dropped, and the change is a version.
5. **Two drawers are reserved:** `.trash` and `.memory`, made in each
   organization the first time its Cowork is read. Neither is renamed,
   moved, changed or deleted, and neither is counted in the depth.
   - Deleting a node moves it, with what it holds, into the trash under a
     free name, and remembers the drawer it left. A node in the trash is
     not changed; restoring it puts it back there, or at the top where
     that drawer is gone, is not a drawer or would be too deep. Deleting
     it for good is its author's, or theirs with `iam:document.manage`.
   - The memory is the bots'. No member route reads or writes it until
     #2889 gives bots their route; a path under it answers as one that
     does not exist.
6. **Every change is a version.** `cowork_node_versions` keeps each
   version's path, body, properties and drawer, and why it was made
   (`create`, `edit`, `move`, `trash`, `restore` or `file`). A change
   names the version it was written over and is merged as ADR-0277
   decision 3 has it; a change that alters nothing is refused.
7. **Search is scoped.** A query of up to 200 characters matches a
   node's name and body by Postgres's `simple` text search, or a name
   that contains it, under a path (`''` for the whole Cowork), at most 50
   results. The trash is searched only when the scope is in it, and the
   memory never by a member.
8. **A file node keeps one file of up to 8 MiB** in `cowork_files`, its
   media type read from its name.
9. **Size counts against a limit.** A node's size is its body,
   properties and drawer, its versions' and its file's bytes, and the
   organization's Cowork holds at most `SpaceLimitBytes` (1 GiB) in all;
   a write that would pass it is refused as `cowork.full`. The limit per
   plan is the owner's to set, asked on #2881, and replaces this one
   when it is.
10. **The API is fourteen routes under `/orgs/{org}/cowork`,** read and
    written with the document permissions: `listCoworkNodes` and
    `createCoworkNode` at `nodes`; `getCoworkNode`, `changeCoworkNode`
    and `trashCoworkNode` at `nodes/{node}`; `moveCoworkNode`,
    `restoreCoworkNode` and `purgeCoworkNode` below it; the versions at
    `nodes/{node}/versions`; the file at `nodes/{node}/file`;
    `searchCowork` at `search`; and `getCoworkUsage` at `usage`. A list
    is a drawer's nodes by name, 200 to a page, without their bodies.

## Consequences

- Mockup 14's screens read one model; pins (#2883), the chat room
  (#2884), the schedule and to-do views (#2885, #2886), the canvas
  (#2887), the bots' memory (#2889) and the move off documents (#2890)
  build on it.
- The documents of ADR-0277 and the nodes are kept side by side until
  #2890, so an organization's documents are not yet in its Cowork.
- No trigger watches the Cowork tables, so a change to a node is not in
  the organization's feed.
- `garam-cli` derives a command for each route, and its generator now
  converts an integer path parameter as it converts a UUID.
