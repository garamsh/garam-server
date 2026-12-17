# ADR 0285: The console edits a canvas node with the Excalidraw editor the desktop uses and saves it over the version it opened

> Status: accepted
> Date: 2026-12-14

Drafted for #2855, which
[ADR-0277](./0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
left out and which the owner put on Cowork's model on 2026-12-13
(documents became Cowork nodes, #2465). It supersedes point 5 of
[ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
for the console: a canvas node is no longer changed on the desktop only.

## Context

A canvas node's body is a canvas
([ADR-0229](./0229-a-canvas-is-a-document-of-pages-and-excalidraw-element-lines-that-the-hub-reads-draws-as-svg-and-keeps-within-limits.md)):
`garam-canvas 1`, then pages of Excalidraw elements, one JSON line each.
The platform checks it on every write and merges a write over an older
version line by line
([ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)).
The console drew a canvas as SVG, page by page, and only the desktop's
editor, built on `@excalidraw/excalidraw` 0.18.1, changed one. A member
working in the browser could make a canvas node (the type picker offers
it) but not draw in it.

## Decision

1. **The console edits with the desktop's editor.** `platform-web`
   depends on `@excalidraw/excalidraw` at the version the desktop pins,
   resolved from the one workspace lockfile, so both apps write the same
   elements. A second, hand-made drawing editor would write a subset of
   them and drop what the desktop draws.
2. **Edit canvas opens it in place.** On a canvas node's page, a caller
   for whom `iam:document.write` is not denied sees the pages as drawn
   and Edit canvas, which swaps them for the editor: a tab for each
   page, Add page, Cancel and Save. Excalidraw and its styles load only
   then, from a module the editor imports lazily. A node in the trash,
   and a body that does not read as a canvas, offer no editor, so such a
   body is shown as it is and never written over. An empty body opens on
   one empty page, which is how a canvas made on the web is first drawn.
3. **Save writes the whole canvas over the version it opened.** Save
   sends the canvas as the body through `changeCoworkNode` with the
   version the page was read at, the same write a page's body takes, so
   the platform merges it into what others saved since and refuses it,
   said in the editor, where the same lines changed. Each element keeps
   every field Excalidraw gave it; the deleted ones are left out. The
   limits the platform keeps (`platform/internal/document/canvas.go`)
   are checked as the person draws (`src/lib/canvas-document.ts`), and
   Save waits until the canvas is within them, saying which one it is
   over.
4. **Images are not added on the web.** The image tool is off: a
   canvas's images stay where they were drawn (ADR-0300), and the
   platform keeps none for a canvas node. An image element already on a
   page is kept as it is.
5. **The fonts come from this app.** `GET /excalidraw/fonts/{…}` serves
   the package's `.woff2` files, and the editor points Excalidraw at
   `/excalidraw/`, so a canvas draws without reaching another site, as
   the desktop's does. The route is outside the sign-in proxy, as other
   static files are. `next.config.ts` traces the fonts into the
   standalone server and passes the package's place under the
   workspace's root as `EXCALIDRAW_PACKAGE`, since the standalone
   output keeps the files at their real place and not pnpm's link.

## Consequences

- A canvas is drawn and changed on the web and on the desktop alike,
  and what one writes the other reads whole.
- The console carries Excalidraw only in the chunk an edited canvas
  loads; a page that edits no canvas does not.
- A change is held in the browser until Save, so two people editing
  the same canvas meet at Save, where the platform merges or refuses,
  not while they draw.
