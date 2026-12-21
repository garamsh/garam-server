# ADR 0338: An organization's pages and canvases keep their content as Yjs state run in goja, and a whole-text write is merged into one update

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decision 1, on what is stored in plaintext; Yjs in goja stands)
> Date: 2026-12-18

Drafted for garam#2960, which reserves no number: 0337 went to SPIFFE
(garam#2955), so this takes 0338, the next free one in this repository's
sequence on `dev`.

## Context

- **What is built.** An organization's Cowork node keeps its body as
  text in `cowork_nodes`, and every change is a version in
  `cowork_node_versions`
  ([ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)).
  A body written over an earlier version is merged into what others
  wrote since by `rebase` (`platform/internal/document/rebase.go`, the
  desktop hub's merge of
  [ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md)
  decision 3), and two writers who changed one place get
  `document.conflict`. Two people typing in one paragraph conflict.
- **What the desktop does.** A personal document's content is a Yjs
  `Y.Text` named `content`, which the desktop core merges by running the
  Yjs reference implementation, bundled into a script, inside goja
  (`garam-desktop/internal/document/goja`, ADR-0228 decision 1).
- **What the owner decided** (garam#2960). An organization's pages keep
  their content as Yjs too, and what a person changes on screen travels
  as Yjs updates. Bots, the CLI and imports go on writing a whole text
  over a version; the platform merges it and puts it in as one Yjs
  update, as ADR-0228 decision 3 does, so `rebase` stays for that path.
  Whether canvases take the same path is this ADR's to settle
  ([ADR-0229](./0229-a-canvas-is-a-document-of-pages-and-excalidraw-element-lines-that-the-hub-reads-draws-as-svg-and-keeps-within-limits.md)).
- **How Go can run Yjs.** Three ways were measured against what the
  platform needs, which is to decode and merge the updates the screen's
  Yjs makes byte for byte, in a pure-Go static binary:
  - *The Yjs reference in goja*, as the desktop runs it. One bundle of
    about 250 KiB; the same code the screen runs, so the encoding cannot
    drift; goja is pure Go. It runs one call at a time per runtime and
    is slower than native code; a page is at most 128 KiB of text.
  - *A Go port of Yjs.* The ports published for Go reimplement the
    update encoding by hand, follow Yjs releases late or not at all,
    and are each kept by one or two people; an encoding a port gets
    wrong is a page two editors see differently, found only in use.
  - *Yrs, the Rust port, from Go*: by cgo it ends the pure-Go static
    build every platform image is; by WebAssembly in a Go runtime it
    adds a second engine and a second implementation of the encoding
    beside the screen's, with a binding to keep.

## Decision

1. **A page's and a canvas's content is Yjs state, a `Y.Text` named
   `content`, kept in Postgres beside the node**: `cowork_live_states`
   holds the state folded so far and the revision it reaches, and
   `cowork_live_updates` the updates after it, each with its revision,
   which moves by one with every update, and who made it. They are
   folded into the state once there are 200, in the transaction that
   keeps the two hundredth. The node's `body` stays the state's text, so
   a list, a search, a read or a bot needs no Yjs. Both tables count in
   the organization's Cowork space.
2. **Go runs Yjs as the desktop does: the Yjs reference, bundled into
   one script run in goja.** `platform/yjs` builds the bundle into
   `platform/internal/document/yjs/engine.gen.js` at the Yjs version the
   desktop pins, and `make -C platform check-gen` fails when it is not
   what `platform/yjs` builds. The process holds one runtime and runs its
   Yjs work one call after another. The bundle is the platform's own and
   not the desktop's: garam-server takes garam by a pinned version
   ([ADR-0333](./0333-garam-server-is-the-private-repository-of-what-runs-on-our-servers-and-takes-garam-by-pinned-version.md))
   and the desktop's engine is internal to its module; the platform's
   also answers what an editor missed by its state vector, which the
   desktop's does not.
3. **An editor exchanges Yjs updates; a whole text is merged, then made
   one update.** An editor joins a node and is answered its state as one
   update and its revision; it pushes each update it makes, which is
   merged and kept as the next revision; one that comes back after being
   away sends its state vector and is answered, as one update, what it
   missed. An update Yjs cannot read, one that builds on edits the state
   does not hold, and one that leaves a body the node may not keep
   (a canvas that does not read, text past 128 KiB) is refused, and the
   editor joins again. A body written whole over a version is merged
   into the latest body by `rebase` as before, refused on the same
   conflict, and the merged text is made the state's by one update of
   the changes between the two texts, each where it stands, so what an
   editor typed elsewhere meanwhile keeps its place.
4. **A canvas takes the same path.** ADR-0229 keeps a canvas as the one
   `Y.Text` of `garam-canvas 1` lines, so editing a canvas live is
   editing that text, and decision 3's refusal of a body the node may not
   keep holds every update to a canvas that reads. A map of elements is
   still `garam-canvas 2` and an ADR of its own (ADR-0229 decision 5).
   No other node type is edited live.
5. **Every change is still a version, and an editor's pushes make one a
   minute.** A push that changes the body is a version of kind `live` by
   its editor; the editor's next push within a minute takes that
   version over, so it is removed and the new one kept. A body written
   over a version taken over this way is refused as `document.conflict`,
   and the writer reads the latest and writes again.
6. **Pages written before this are seeded, not migrated in SQL.** A node
   with no state is given one inserting its body the first time an editor
   joins it or pushes to it, under the node's row lock; a whole-text
   write to a node with no state changes only the body. SQL runs no Yjs,
   and seeding on first use leaves untouched pages as they are.

Rejected:

- **A Go port of Yjs** or **Yrs from Go**, for the reasons measured
  above.
- **The desktop's engine imported from garam.** It lives under
  `garam-desktop/internal`, which no other module may import; making it
  a shared module of garam is a change to garam and to the desktop that
  this ADR does not need to hold the platform's state.
- **Yjs state in the node's row.** Every push would rewrite the whole
  state; an update row is the size of the edit.
- **A version a push.** A person typing would make a version a
  keystroke, each the whole body, against the organization's space.
- **Bots as Yjs clients**, rejected by ADR-0228 for the same reasons:
  a model writes a whole text, read some time before it writes it.

## What it supersedes

Nothing. ADR-0287's "every change is a version, merged over the version
it was written on" stands, with decision 5's versions taken over.

## Consequences

- Two people changing one paragraph at once both keep their work; two
  writers of whole texts over versions still conflict as before.
- The platform's Yjs work runs one call at a time in each process.
- A bot that read a page someone is typing in may be told to read again
  more often, for each minute's version is taken over by the next push.
- The bundle is generated and committed; `check-gen` needs Node and
  pnpm beside Go.
- The endpoints that carry joins, pushes, catch-ups and the stream of
  updates (garam#3104) are in; the desktop's organization editor that
  uses them follows in its own change, until which nothing pushes, and a
  whole-text write keeps any state there is up to date.

## Signs the decision was wrong

- Pushes queue behind the one runtime, or a page's merge takes long
  enough to be felt while typing.
- The platform and the screen read one page's updates differently.
- Bots' writes to pages being typed in are refused so often that they
  stop finishing their work.
- Live states grow toward the space limit while their pages stay small.
