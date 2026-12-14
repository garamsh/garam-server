# ADR 0300: Documents become Cowork pages, canvases and drawers keeping their IDs and history, and the Documents screens go

> Status: accepted; superseded in part by
> [ADR-0285](./0285-the-console-edits-a-canvas-node-with-the-excalidraw-editor-the-desktop-uses-and-saves-it-over-the-version-it-opened.md)
> (point 5: the console edits a canvas node too)
> Date: 2026-12-14

Drafted for #2890, the last step of #2460 under the owner's mockup 14
(screens `03` and `06`) and the Cowork structure decided on #2465. It
moves the documents of
[ADR-0277](./0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
into the organization's Cowork of
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md),
and the hub's documents of
[ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md)
into the personal Cowork that
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
keeps on the PC.

## Context

The owner decided on #2465 that there is no Documents menu: a document
is a page or a drawer in Cowork, an organization's on the platform and
a person's on their PC. Until now the console kept Documents as a
section opened from the foot of Cowork's column, and the desktop kept
the hub's documents in its database with a Documents screen opened the
same way ([ADR-0292](./0292-a-spaces-menu-is-chat-inbox-cowork-and-bots-for-the-person-and-cowork-products-bots-and-people-for-an-organization-with-icons-from-one-lucide-set.md)).
Deleting a document becomes moving it to Cowork's trash (#2857).

## Decision

1. **What each becomes.** A folder becomes a drawer, a document a page
   in its folder's drawer, or at the top, and a canvas document
   ([ADR-0229](./0229-a-canvas-is-a-document-of-pages-and-excalidraw-element-lines-that-the-hub-reads-draws-as-svg-and-keeps-within-limits.md))
   a canvas node. Each keeps its ID, its author, its last editor, its
   created and changed times and every version, so a link or a record
   that names it still finds it and its history reads as it did. A
   title becomes a name: a `/` becomes `-`, a line break or a tab a
   space, the spaces and dots it starts with go, it is cut to 100
   characters, and a name the drawer holds already takes the lowest
   free ` (n)`. A title that leaves nothing is `Document` or `Folder`.
   A page's description, which a node has no place for, opens its body
   as a paragraph where the body still fits 128 KiB; a canvas's is
   dropped. HTML and text documents become pages whose body is their
   content as it was.
2. **An organization's documents move in migration `000130`.** It makes
   the trash and the bots' memory where the organization had none,
   writes the nodes and their versions, and drops `org_documents`,
   `org_document_versions` and `org_document_folders`. A document only
   its author and the administrators could change (`view`) is changed
   by every member who writes in Cowork from then on: a node has no
   access of its own. The way down puts the tables back empty, and the
   nodes stay.
3. **The PC's documents move at the app's start, once.** The hub's
   folders and documents are kept as node files with their history
   (`disk.Store.Keep`); folders deeper than three, the deepest a drawer
   goes, put what they hold in their deepest ancestor that is a drawer.
   A folder's rules for participants, which a personal Cowork does not
   have, are not kept. When every one is kept the move writes
   `.documents-moved` in the Cowork's folder and does not run again;
   a move cut short is taken up at the next start, skipping the IDs
   already kept, and the app opens meanwhile. A canvas's images stay in
   the hub's database under its ID, which the canvas node keeps, and
   the Cowork screen draws them from there.
4. **The Documents screens go.** The console's `…/documents` routes,
   its Documents section and the `documents.*` words, and the
   desktop's Documents and organization Documents screens, their
   column's link and the `docs.*` words, are removed; the canvas words
   stay as `canvas.*`. The platform operations that only those screens
   called go: `listDocumentFolders`, `createDocumentFolder`,
   `listDocuments`, `createDocument`, `moveOwnDocuments`, `getDocument`
   and `changeDocument`, with their SDK functions and CLI commands. On
   the desktop, the page's bindings keep only a canvas's images
   (`DocumentService.CanvasImages`, `PutCanvasImage`); the material
   service no longer tags documents.
5. **A canvas opens in Cowork.** The console draws a canvas node page by
   page, as Documents did, and changes it on the desktop only. The
   desktop draws a canvas node with its editor and, where it is
   edited, keeps what is drawn as its body.
6. **The bots' document tools stay.** The hub's document service, its
   live editing and the bots' document tools (`list_documents`,
   `read_document` and the rest) keep working on the hub's database,
   since bots still call them; the Cowork tools of #2889 are how a bot
   reaches what was moved. Whether those document tools go is the
   owner's to decide (#2890).

## Consequences

- No Documents screen or route remains; a document opened from a link
  or a record opens in Cowork by its ID.
- A document a bot writes with the document tools after the move stays
  in the hub's database, where no screen shows it, until the owner
  decides what becomes of those tools.
- The move is one way: the way down of `000130` does not bring the
  documents back, and the desktop does not move a node back into the
  hub.
- Nothing writes Cowork through a feed trigger, so the move reaches no
  feed.
