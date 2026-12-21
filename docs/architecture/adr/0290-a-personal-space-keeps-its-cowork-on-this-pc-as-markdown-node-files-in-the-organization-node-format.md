# ADR 0290: A personal space keeps its Cowork on this PC as markdown node files, in the organization's node format

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decisions 1 to 3: the copied rules and the plaintext file named by
> path)
> Date: 2026-12-13

Drafted for #2882, under #2460 and the owner's mockup 14 (screens `03`
and `05`). It is the personal counterpart of
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and sits beside the documents of
[ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md),
replacing none of them.

## Context

Mockup 14 decides that a personal space's nodes are stored on that PC,
never on the server, with no storage choice offered, and that a node is
a markdown body plus properties whose path is its key. The person's
bots on the same PC read the tree directly. ADR-0287 settles the node
format for an organization in Postgres; the desktop needs the same
rules over files, and its module cannot import
`platform/internal/document`, which Go keeps to the platform module.

## Decision

1. **The rules are copied, not shared.** `garam-desktop/internal/document/node.go`
   carries ADR-0287's types, names, paths, depth, drawer schema,
   properties, change and search rules, copied from
   `platform/internal/document/node.go`, because Go's `internal` rule
   keeps that package to the platform module. Three rules differ: a
   `person` field holds a participant ID of the hub rather than a GRN,
   a body written over an earlier version is merged by the desktop's
   own rebase (ADR-0228) with the same refusal, and a personal Cowork
   has no size limit, since the disk is the person's.
2. **The tree is files.** It is kept in `cowork/` beside `hub.db`
   (`$XDG_DATA_HOME/garam/desktop/cowork`), 0700, files 0600. The node
   at path `p` is the file `p.md`: a head between `---` lines, one
   `key: value` per line with the value in JSON (so YAML reads it
   too) holding its ID, type, author, editor, version, times,
   properties and, as they apply, its drawer, the drawer it was trashed
   from and its file's media type and size; then its body. A drawer's
   children are in the folder `p`, and a file node's file is the file
   `p`. A node therefore needs both `name.md` and `name` free in its
   drawer, so a drawer holds no `x` beside an `x.md`, and a name a
   stray file holds is taken.
3. **The ID is in the file, the path is where it lies.** A rename or a
   move renames the files and keeps the ID; the store finds a node by
   an index of paths it reads again from the disk when it misses, so a
   file moved by hand is still found.
4. **Every change is a version, kept as a node file** under
   `.history/<id>/<version>.md`, with the path, the kind (`create`,
   `edit`, `move`, `trash`, `restore` or `file`), the editor and the
   time. Deleting a node for good deletes its history and what it
   holds.
5. **The trash and the bots' memory are `.trash` and `.memory`,** made
   when the store opens. The trash keeps ADR-0287's rules. The owner of
   the PC is the owner of every bot on it, so the owner reads the
   memory, searches it when the scope is in it, and writes nothing in
   it until #2889 gives bots their tools.
6. **Search is scoped** as in ADR-0287 decision 7, by a case-folded
   match of the name or the body, the latest change first, 50 at most.
7. **The page reaches it through `CoworkService`,** bound in
   `internal/app/document.go`, which writes as the owner and sends
   `cowork-changed` with the node after each write.

## Consequences

- A personal Cowork leaves this PC only as a shared page's copy, which
  the sharing issue adds; backup and sync come later through the
  person's own storage connector.
- A change to ADR-0287's rules is made twice, in the platform and in
  the desktop, until the rules move to a module both may import.
- The store serializes its own writes and is the one writer; a bot or
  the person editing a file by hand is read as the file stands.
