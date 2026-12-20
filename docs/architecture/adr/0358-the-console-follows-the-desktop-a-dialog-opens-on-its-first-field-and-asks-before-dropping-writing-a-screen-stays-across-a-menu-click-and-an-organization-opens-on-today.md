# ADR 0358: The console follows the desktop: a dialog opens on its first field and asks before dropping writing, a screen stays across a menu click, and an organization opens on today

> Status: accepted
> Date: 2026-12-21

Drafted for the second round of the UI and UX review of the console and
the desktop app, whose report
(`/var/tmp/garam/uiux-review/round2/report.md`) listed what to fix on
each and where the two differ, the desktop's way to be followed. Of the
mockups drawn for the open questions
(`/var/tmp/garam/uiux-review/mockups/round2/`), Cupa chose S1-1, S2-1,
S3-1, S8-2, S9-3 and S10-1 on 2026-12-21, with three conditions: the
landing keeps its one sentence and Download with only an app screen
added under them, the S2 and S3 lines are one line each, and with
nothing due S3 shows Chat rather than empty rows. This ADR records the
web's side, garam-server's console and site; the desktop's side is
garam ADR-0364, and each points at the other. It amends
[ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
in where Inbox leads and what a new Cowork item does,
[ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
in what Home shows, and
[ADR-0116](./0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
in how an empty state is drawn.

## Context

- **Writing was lost without a word.** Cowork's new item, rename, body,
  to-do and schedule dialogs are the console's confirmation dialog,
  which put focus on Cancel: typing did nothing and Enter closed it.
  Escape closed a dialog with a body written in it and dropped the
  text. The desktop puts the cursor in the name and its dialogs dim
  the page behind them; the console's backdrop was a tenth of black.
- **Every menu click showed a skeleton.** Each section under an
  organization had a loading boundary, so a click replaced the screen
  with grey bars for 0.6 to 1 second, in the list's shape even where
  the screen was Chat.
- **Inbox led nowhere of its own.** The web has no inbox, so the entry
  opened the organization's Home, which was then marked Inbox and held
  nothing received. The mail an administrator sends every member
  ([ADR-0282](./0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md))
  is what the desktop's Inbox shows, and sat under People.
- **Home repeated what the menu lists.** Its bot cards and teams are
  Bots and Admin › Groups again; what the caller has to do today was on
  Cowork's home, below its own title.
- **Each place had more than one name**, the palette's ("Mail",
  "Groups and leads") apart from the menu's ("Inbox", "Groups"), and
  Korean sentences mixed ~어요 with ~습니다 and showed both forms of a
  particle ("소유자(으)로").
- **The desktop opens what was made**; the console opened a new page
  only, leaving a to-do or a meeting in the list with nothing said.

## Decision

1. **A console dialog opens on its first field.** The shared action
   dialog puts focus in its first input, textarea or select, and on
   Cancel only where it has none; Ctrl+Enter (Cmd+Enter) sends it.
   Escape or Cancel with a field changed asks "Discard what you
   wrote?" with Keep writing and Discard; with nothing written they
   close at once. A dialog's title names what it does ("Rename Plans")
   (`platform-web/src/app/console/_components/action-dialog.tsx`).
2. **A dialog, the palette and the menu sheet dim the page and open in
   120 ms**, the window growing from 96% while it and the dim fade
   (mockup S8-2). The design package's backdrops are restyled in
   `platform-web/src/app/overlays.css`, which is authoritative for it,
   until `@garam/design` carries it.
3. **A menu click keeps the screen on show.** The organization's
   sections, Home and the store have no loading boundary, a console
   link prefetches its route whole on intent, and the shell reads each
   screen again after it opens and swaps it in place
   (`_components/refresh-behind.tsx`). A detail page keeps a skeleton
   in its own shape.
4. **Inbox is the mail sent to every member.** The entry opens
   `…/mail`, named Inbox there and in the palette; People holds People
   alone. Home belongs to no entry and is reached by the organization's
   name.
5. **An organization opens on today** (mockup S3-1). Home shows the
   organization's name and counts, then one row each for the caller's
   next open to-do, their next meeting and the last thing one of the
   organization's bots said to them, each opening the thing. A row with
   nothing in it is left out; with nothing in any, the organization
   opens on Chat. A read garam did not answer is said and does not
   count as nothing.
6. **An empty section is centred** (mockup S2-1): its icon drawn large
   and soft, one line, a short line where one helps, at most one
   button, and no box around it.
7. **A screen's title is bold, a page's headings a step lighter**
   (mockup S9-3): 28px at 700 for the title, 23px and 18px at 550 for a
   Cowork page's headings, 14.5px for its body.
8. **The console takes the desktop's words and ways**: "Nothing here
   yet" for an empty drawer, "Unassigned" for no one, "This drawer's
   default", Pin before Rename in a row's menu, a new item of any type
   opened once made, and one name per place across the menu, the
   palette and the screens. Korean is written in ~습니다, and a particle
   after a filled-in word takes the form the word needs
   (`platform-web/src/lib/messages/index.ts`).
9. **The landing shows the app** (mockup S1-1, as conditioned): its one
   sentence and Download stay, there from the first frame, with one
   screenshot of the desktop app under them; the header offers Sign in
   and not also "Open the console", and the footer does not say the
   sentence again.

## Consequences

- A menu click usually changes the screen at once, and every opened
  screen costs a second read in the background; a click on a route
  never hovered waits on the server with the old screen in place and
  no skeleton.
- What Home showed of bots and groups is on Bots and Admin › Groups
  only; a member with nothing due lands in Chat.
- The overlay rules live in the console while `@garam/design` keeps
  its tenth of black; the desktop's side (garam ADR-0364) is where the
  package changes, and this file goes when it does.
- The landing's screenshot is a file in `site-web/public/landing/`,
  replaced by hand when the app changes.
- What Cowork's writing, board, calendar and table become is left to
  the data model being redrawn for them; this changes none of it but
  the discard question.

## Signs the decision was wrong

- People report a menu click that seems to do nothing: the old screen
  stays too long for a route nobody hovered, and a pending mark or a
  skeleton is needed after all.
- The second read behind each screen shows up as load on the API, or
  as a screen visibly changing under the reader's eyes.
- Members open Home to find their groups or bots and miss them, or
  land in Chat when they wanted the organization.
- People keep pressing Escape to throw writing away and find the
  question in the way.
