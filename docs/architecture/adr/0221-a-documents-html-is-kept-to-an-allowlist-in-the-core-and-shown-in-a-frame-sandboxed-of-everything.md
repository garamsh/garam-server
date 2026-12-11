# ADR 0221: A document's HTML is kept to an allowlist in the core and shown in a frame sandboxed of everything

> Status: accepted
> Date: 2026-12-11

Drafted for #2390, which reserves no number: 0221 is the next free one
on `dev` and in the open pull requests.

## Context

[ADR 0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
decision 18 has a document's HTML shown in a sandboxed frame with no
script, no bound method and no remote load, since a bot may have
written it, and #2390 holds Markdown that carries HTML to the same and
has no link or form navigate the app. The page is a Wails page in the
system's web view, whose window reaches every method the core binds;
a script that ran in it, or in a frame of its origin, could send chat
as the owner, approve what is held or remove documents.

A frame's `sandbox` attribute is the browser's own isolation, but it
holds only where the web view honours it, and the page's tests run in
jsdom, which loads no frame. A sanitizer alone holds whatever the web
view does but leaves a missed case running in the page itself. The
page also has to render Markdown, which it has no library for.

## Decision

1. **The core renders and keeps.** `internal/document/` renders `md`
   with goldmark (GitHub's dialect, the HTML it carries passed on) and
   keeps the result, and `html` as it is, to an allowlist with
   bluemonday: text, structure, lists, tables, `details`, a checkbox
   with no form, styles from a fixed list of properties with values
   bluemonday checks, and an `img` whose source is a `data:` URL of an
   image. It keeps no script or its content, no event handler, no
   `style`, `link`, `meta` or `base` element, no frame, object, form,
   media or SVG, and no URL but that image's: a link keeps its text and
   loses its address. `txt` is never HTML: the page shows it as text.
2. **The page shows the kept HTML only in a frame whose `sandbox`
   attribute is present and empty,** from `srcdoc`, with no referrer.
   Its document has an opaque origin, so it reaches neither the page
   nor the bound methods, and it runs no script, submits no form,
   opens no window and navigates nothing outside itself. The page puts
   no document's HTML into its own tree.
3. **The frame's document opens with its own policy,** before anything
   else in it: `default-src 'none'; img-src data:; style-src
   'unsafe-inline'; base-uri 'none'; form-action 'none'`, so even HTML
   that passed the allowlist and a web view that ignored the sandbox
   load and run nothing. The frame's look is a style element the page
   writes, in the desktop's colour scheme.

Rejected:

- **The frame alone, with the HTML as the bot wrote it.** Nothing in
  the page's tests holds the sandbox, and one web view that honours it
  partly leaves a bot's script beside the bound methods.
- **The allowlist alone, rendered into the page's tree.** One miss in
  the allowlist runs in the page.
- **Rendering and sanitizing in the page** (a Markdown library and
  DOMPurify). Two packages in the page, and the core, which a bot's
  tools also reach, would hold no rendering another host could take.
- **Keeping `style` elements.** A sheet can ask for a remote font or
  image, which only the policy would stop; inline styles of the fixed
  list cover what a report needs.

## Consequences

- A bot's HTML loses its scripts, its sheets, its links' addresses and
  any image it does not carry; a report with a remote image shows its
  alternative text.
- The frame has a fixed height and scrolls inside, since no script
  measures its document.
- `garam-desktop` depends on goldmark and bluemonday.
- Isolation in the web view itself is held by the attributes the
  page's tests read and by a check on a real PC; jsdom loads no frame.

## Signs the decision was wrong

- WebKitGTK runs a script, loads a remote resource or reaches
  `window.wails` from a frame `sandbox=""` with this policy.
- Owners or bots ask for documents that need links, remote images or
  their own sheets, and the allowlist grows towards the HTML a bot
  writes.
- The kept HTML differs from what the owner sees often enough that
  documents are written in `txt` to avoid it.
