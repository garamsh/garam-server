# ADR 0454: The landing shows the desktop's work in steps and says where everything is kept

> Status: accepted
> Date: 2026-12-27

Of the mockups drawn for garam.sh's first screen
(`/var/tmp/garam/uiux-review/landing/v1/`), the B set was chosen on
2026-12-27. It amends
[ADR-0358](./0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
in what the landing holds and what its header and footer offer, and
[ADR-0361](./0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md)
in how the desktop app is shown.

## Context

- One sentence, one button and one screenshot (ADR-0358, ADR-0361) do
  not say what working with a bot is like, nor where what a person
  writes is kept.
- A screenshot is replaced by hand in four files at each change of the
  app, its text cannot be read on a phone, and no one part of it can be
  looked at.
- A page that takes the wheel to tell a story changes how scrolling
  behaves, which a reader did not ask for.

## Decision

1. **The landing is the sentence and Download, the work in four steps,
   where everything is kept, and Download again.** The steps are
   handing work to a bot, a bot handing it to bots, being asked to
   decide, and receiving a document. The header carries Sign in and,
   off the download page and where the window is wide, Download; the
   footer carries the download, sign-in, the legal pages, the support
   address and the other language.
2. **The desktop app is drawn in HTML, not photographed**, with sample
   work in the page's language. It is hidden from a screen reader,
   which gets one sentence for it, and nothing in it takes focus.
3. **The scroll is the browser's own.** In a window at least 1000 by
   560 pixels, with scripts on and motion not reduced, the app is
   `position: sticky` and only which sentence shows and which part of
   the app is looked at change, each in its own time: an observer says
   which stretch of the page is at the top. Anywhere else the steps
   stand one under the other, each with the app at that step. Which of
   the two applies is CSS's to say, so the server's HTML holds every
   word and nothing moves when the script arrives.
4. **A sentence on the page states what the released product does.**
   `site-web/src/app/(marketing)/__tests__/claims.test.ts` holds what
   this repository can check of them.

## Consequences

- The app's drawing is code the site keeps: a change to the desktop's
  chat does not reach it until someone changes it here, and nothing
  detects the difference.
- The four screenshot files are gone.
- The landing ships a client component and the app's words five times
  in its HTML, once for each picture of it.
- What the desktop app does is another repository's, so those
  sentences are checked by the reviewer and no test.

## Signs the decision was wrong

- A visitor who installs the app does not recognise the screen the
  landing drew.
- The pinned part is reported as a page that will not scroll, or its
  sentences are passed before they are read.
- The landing's first paint is measured later than the screenshot's
  was, or its layout shift passes 0.1.

## Rejected alternatives

- **Scroll-driven animation in CSS.** It ties each change to the
  scroll position, so a reader who stops between two steps sees two
  sentences half shown.
- **A screenshot per step.** Sixteen files to replace by hand, and no
  part of them can move.
