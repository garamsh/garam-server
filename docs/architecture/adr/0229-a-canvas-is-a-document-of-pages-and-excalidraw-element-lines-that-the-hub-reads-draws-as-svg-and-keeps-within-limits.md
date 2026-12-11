# ADR 0229: A canvas is a document of pages and Excalidraw element lines that the hub reads, draws as SVG and keeps within limits

> Status: accepted
> Date: 2026-12-12

Drafted for #2480, which reserves no number: 0229 is the next free one
on `dev` and in the open pull requests, which hold none after 0228.

## Context

- **What is built.** A document is a title, a description and content
  in `md`, `html` or `txt` of at most 128 KiB, kept as one Yjs `Y.Text`
  that people and bots edit together, with versions, suggestions and
  draft copies merged by line over the version they were written from
  ([ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md)).
- **What the first release asks** (#2460, #2480). A document type for
  design work: pages, shapes, text and sketches placed on a board, that
  a person and a bot edit at once, and that either can export.
- **What the page already does** (#2522, a draft). Its editor is
  Excalidraw and writes a canvas as text in the document: a signature
  line, a `# ` line per page and one Excalidraw element as JSON a line.
  It asked for a stored format, rendering and limits to build on.
- **What the engine holds.** The engine in `garam-desktop/engine/` opens
  one `Y.Text` per document. A map of elements per page would change
  the engine, the stored state and every merge path of ADR-0228.

## Decision

1. **A canvas is a document whose format is `canvas`.** Its content is
   the first line `garam-canvas 1`, then for each page a line `# `
   followed by `{"id","name"}` as JSON, and under it the page's elements
   in drawing order, one Excalidraw element as JSON a line, lines
   separated by `\n`. It is the one `Y.Text` of ADR-0228, so editing
   together, suggestions, draft copies, versions and undo apply to it
   as they are, and two edits to different elements, one line each,
   merge. A field of an element the hub does not know stays in its line.
2. **The hub keeps only what reads.** A canvas is refused unless every
   page has an id no other has and a name of at most 200 characters,
   every element is one JSON object with an id no other of its page has,
   a type of `rectangle`, `diamond`, `ellipse`, `arrow`, `line`,
   `freedraw`, `text`, `frame` or `image`, and numbers in range, and
   every color is a hex, a function or a plain name. The limits are 32
   pages, 1000 elements a page, 16 KiB a line and the document's
   128 KiB for the whole, which keeps the largest canvas within what a
   bot's answer carries. A live update that leaves text that does not
   read ends its session as one that leaves text a document may not
   hold does.
3. **The hub draws a page as SVG.** `document.HTML` answers a canvas as
   one SVG a page, and `document.CanvasSVG` one page's, made only of
   numbers, colors that passed decision 2 and escaped text, so it holds
   no script, style sheet or address. An `image` element is drawn as a
   placeholder: Excalidraw keeps the bytes of an image outside its
   elements, and the hub holds none. PNG is the page's to draw from the
   SVG.
4. **A bot reads and exports a canvas through two tools.** `read_canvas`
   lists the pages, or one page's elements with their place, size and
   text; `export_canvas_page` answers a page's SVG as text. A bot adds
   or changes an element by writing its line through `create_document`,
   `change_document` or a suggestion, over the version it read.
5. **The stored format is versioned by its first line.** A model of a
   map per page, with an element changed by Yjs rather than by line,
   would be `garam-canvas 2` and an ADR of its own.
6. **`documents.format` accepts `canvas`.** SQLite changes a check only
   by rebuilding the table, so the store runs each migration with
   foreign keys off, the way SQLite documents it, and the migration
   rebuilds `documents` with the new check and keeps every row, version,
   suggestion and copy.

## Alternatives rejected

- **A Yjs map of pages and elements now.** It fits two editors best,
  but it moves the engine, the stored state and the merges, and the
  editor of #2522 already writes the line format.
- **A canvas as `txt` the page recognises.** It leaves the hub unable to
  refuse a broken canvas, render it or tell a bot what it is.
- **Raising the content limit for canvases.** A bot reads a document in
  one answer, and freehand strokes are what a line limit and a point
  limit cap instead.

## What it supersedes

Nothing. It adds a format to ADR-0228's documents.

## Consequences

- Two editors changing one element, or one page's name, conflict as two
  editors changing one line of text do.
- A freehand stroke is one line, so a canvas of long strokes reaches
  the 128 KiB sooner than one of shapes.
- A canvas keeps no image. Images are a follow-up with a store for
  their bytes.
- Every migration runs with foreign keys off, then on again.

## Signs the decision was wrong

- Editors often conflict on the same line while working on different
  parts of one element.
- A canvas people make reaches 128 KiB before it is large.
- A second client needs elements the line format cannot carry.
