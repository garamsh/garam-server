# ADR 0361: A screen's one filled button takes no colour, and the site speaks the browser's language

> Status: accepted
> Date: 2026-12-21

Drafted from a review of how finished garam.sh's first screens look
(52 of 70, 2026-12-21), which measured the landing, the download page, the sign-in pages, the
console's first screen and the legal pages against Linear, Raycast,
Vercel and Arc. The lead decided its two open questions on 2026-12-21:
the filled button, and the language of the site's pages. It amends
[ADR-0103](./0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)
in what the accent colours and
[ADR-0358](./0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
in how an empty section's icon is drawn and how the landing is set.

## Context

- **The accent was on every primary action.** ADR-0103 gives the
  system one indigo accent, and the design package fills the default
  button with it. The landing stacked three blues (the button and its
  shadow, a glow, a ruled grid); every compared product fills its first
  button without colour and spends colour in one place. garam's own
  rule is that a screen is quiet and the colour is a bot's face.
- **The site spoke English to everyone.** The console words itself in
  the person's language (ADR-0256), so a Korean browser read the
  landing and sign-in in English and the console, one click later, in
  Korean. `/privacy/ko` and `/terms/ko` were served as `lang="en"`.

## Decision

1. **A screen has one filled button, and it is filled without colour:
   near-black on the light theme, near-white on the dark one.** Each
   app sets `--primary` and `--primary-foreground` to the foreground
   and background it already uses
   (`site-web/src/styles/primary.css`,
   `platform-web/src/styles/primary.css`); every other action is an
   outlined or a text button. What reads `--primary` (a chosen option,
   an unread count, a stepper) follows it. The indigo accent stays on
   the focus ring and the brand, so ADR-0103's one accent still holds
   and stops being the fill of an action.
2. **The landing, the download page, sign-in and registration are in
   the browser's language**, the first `Accept-Language` entry naming
   Korean or English, else English: ADR-0256's rule without its cookie,
   which the console's origin holds and the site never reads
   (ADR-0131). The privacy page and the terms keep one address per
   language and are served in it; `/abuse` stays English. The site's
   proxy resolves the language per request and the root layout writes
   it to `<html lang>`, so these pages are rendered per request, and
   the answer varies by `Accept-Language`
   (`site-web/src/proxy.ts`, `site-web/src/lib/locale.ts`). The words
   are short; the refusals the forms show are said in Korean where the
   site holds a Korean sentence for them
   (`site-web/src/features/auth/refusal-words.ts`).
3. **The landing's app shot is the desktop app at work**, in the
   page's language and the system's light or dark, taken at 3200 by
   2000 from the desktop's own screens with demonstration data and
   fetched at the width the layout needs, one of the four.
4. **An empty section's icon sits on a neutral plate**, 64 pixels, the
   muted surface and text, and its action is 36 pixels tall.
5. **The site's Latin letters come from a preloaded face, and text
   waits for it.** Pretendard's Latin subset, the one file every page
   needs, is also loaded through `next/font` at `display: block` and
   heads the site's font stack (`site-web/src/styles/latin.css`); the
   package's dynamic-subset stylesheet still carries the Hangul
   subsets. Text set first in a fallback and reset in Pretendard
   reflowed the download page at 390 pixels (CLS 0.175 in half the
   loads).

## Consequences

- The site's pages are no longer prerendered: each reads the request's
  language. The landing was the one static page among them, and its
  render reads nothing else.
- A Korean visitor meets one language from the landing to the console.
- A sentence the platform SDK words and the site holds no Korean for
  is shown in English on a Korean page.
- The Google button is drawn from the branding guidelines' custom
  button rather than Google's image, so it takes the form's width and
  the page's language.

- On a slow first visit the site's text appears when its 38 KB Latin
  face has arrived rather than before, in a fallback; a later visit
  has it cached.

## Signs the decision was wrong

- A person cannot tell the primary action from the outlined ones on a
  screen that has both.
- A visitor whose browser names Korean asks for the English pages, or
  the reverse, often enough that a choice on the site is wanted.
- The site's text is measured invisible past its first second on a
  real connection.

## Rejected alternatives

- **Overriding the button's variant by slot instead of the token.**
  It would leave a chosen option, an unread count and a stepper indigo
  beside a neutral button, two emphases for one meaning.
- **Rewriting the pages under a `[lang]` segment** so each stays
  static. It moves every route of the site for one attribute, and a
  per-request render of these pages costs a few milliseconds.
- **The Latin face at `display: swap` with a fallback sized to it.**
  Where the sized fallback (Arial) is not installed, as on Linux, the
  browser set the text in the package's face for the same file and
  fetched it twice.
