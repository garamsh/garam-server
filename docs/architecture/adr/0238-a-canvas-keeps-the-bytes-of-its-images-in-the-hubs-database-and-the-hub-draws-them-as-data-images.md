# ADR 0238: A canvas keeps the bytes of its images in the hub's database, and the hub draws them as data images

> Status: accepted
> Date: 2026-12-12

Drafted for #2544. The number follows 0232, which two open pull
requests hold (#2566 and #2567); 0230 is #2547's and 0231 is on `dev`.

## Context

- ADR-0229 keeps a canvas as lines of text and draws an `image` element
  as a placeholder, because Excalidraw keeps an image's bytes outside its
  elements, under the element's `fileId`, and they do not fit the
  document's 128 KiB.
- No storage outside the hub is used: the hub's one database, `hub.db`,
  holds a document and all that is kept of it.

## Decision

1. **The bytes are rows of a table of the hub's database.** `canvas_images`
   holds, for a canvas document, an id (the element's `fileId`), a mime
   type, the bytes and when they were put, and goes with the document
   (`ON DELETE CASCADE`). They are not in the document's text, its
   versions, its suggestions or its copies, so the 128 KiB and ADR-0228's
   merges are untouched.
2. **Only four types are kept, and the bytes must be that type.** PNG,
   JPEG, GIF and WebP, each checked against what the bytes are, not what
   the caller says. SVG is none: it carries script. An id is 1 to 64
   letters, digits, `-` or `_`.
3. **A canvas keeps at most 2 MiB an image, 32 images and 16 MiB of
   them.** A put over one of the same id replaces it. A put that would
   pass a limit is refused with `ErrImage`; before it, the images no
   element names and put more than an hour ago are forgotten, so a
   canvas does not fill with what was removed from it, and one put just
   before its element is written is not lost.
4. **Whoever edits the canvas puts an image; every participant reads
   them.** `Service.PutImage` is allowed where `mayEdit` is, as a change
   to the document is; `Service.Images` answers a canvas's images. The
   page reaches them through `DocumentService.PutCanvasImage` and
   `CanvasImages`.
5. **The SVG draws them.** `document.CanvasSVG` and `document.HTML` take
   the canvas's images and draw an `image` element whose `fileId` has
   bytes as an SVG `<image>` with a `data:` URL made of the checked mime
   type and the bytes in base64, and one that has none as the
   placeholder. It still holds no script, style sheet or address. A
   bot's `export_canvas_page` answers the SVG with them.
6. **The page offers the image tool,** reads the images when it opens a
   canvas and puts one when the person adds it, before the element that
   names it is written.

## Alternatives rejected

- **The bytes in the element's line as base64.** An image passes 16 KiB
  and 128 KiB at once, and every edit of the canvas would carry it.
- **Files beside `hub.db`.** A second thing to back up, move and remove
  with the document.
- **SVG images.** They need a sanitiser to be kept safe, which the hub
  does not hold.

## What it supersedes

ADR-0229 decision 3's placeholder for an `image` element, where the hub
holds its bytes, and the consequence "a canvas keeps no image".

## Consequences

- `hub.db` grows by up to 16 MiB for each canvas.
- An image is not in the canvas's versions: undoing the version that
  added an image element leaves its bytes, which are forgotten an hour
  after no element names them.
- A bot cannot put an image; it reads one drawn by a person in the
  exported SVG.

## Signs the decision was wrong

- Canvases reach 16 MiB of images before they are large.
- Bots need to put an image, which asks for a tool and a limit of its
  own.
