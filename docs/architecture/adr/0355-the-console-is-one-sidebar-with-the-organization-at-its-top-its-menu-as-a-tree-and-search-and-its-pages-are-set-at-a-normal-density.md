# ADR 0355: The console is one sidebar with the organization at its top, its menu as a tree and search, and its pages are set at a normal density

> Status: accepted; amended by
> [ADR-0384](./0384-only-the-menus-current-entry-is-unfolded-and-a-chat-is-a-pane-whose-messages-alone-scroll-with-a-face-on-every-bot-and-the-reason-no-answer-came.md) (what is unfolded),
> [ADR-0389](./0389-an-unread-chat-is-a-dot-and-a-new-chat-is-chosen-in-a-dialog.md) (the Chat row's unread mark) and
> [ADR-0399](./0399-the-consoles-menu-is-two-groups-the-persons-own-addresses-name-the-organization-in-their-query-and-the-proxy-draws-them-with-the-organizations-pages.md) (the menu's entries and its top)
> Date: 2026-12-21

Drafted for garam#3189, the UI and UX review of the console, after
[ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
decided the menu's entries and left how they are shown to the owner's
mockup. The owner chose menu A, a left sidebar with the menu as a
one-line tree and Ctrl+K, and density B, normal, from the mockups in
`/var/tmp/garam/uiux-review/mockups/menu/` and `…/density/`, and asked
that the organization rail be removed into the one column. It
supersedes
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
in its rail and its drill-down, amends
[ADR-0272](./0272-the-desktop-and-the-console-show-the-store-as-a-shop-window-a-product-an-order-and-my-orders-and-an-organizations-products-read-from-the-platform.md)
in where the console's Store is reached, and amends ADR-0354 decision 7
in Home's parts. Their other decisions stand.

## Context

- **Two columns did one column's work.** A 64 pixel rail held the
  organizations, the Store, the app's settings and the account; beside
  it the list column showed the menu, and choosing an entry replaced the
  menu with that entry's lists under a "‹ name" row. Where a person was
  could be read only from that row, and moving between two entries took
  a step back each time (review A4, B2).
- **The organization rail's badges named nothing.** An organization was
  a two-letter tile, so a person in two organizations told them apart
  by colour (review A1).
- **Search was a shortcut alone.** The command palette finds pages,
  bots, people and settings, and nothing on screen said it was there.
- **Pages were set loose.** Home stacked four sections of sentences,
  and tables and headers took more room than what they held.

## Decision

1. **The console's shell is one sidebar, 240 pixels wide** from 768
   pixels up, and a sheet behind a top bar's button below that
   (`platform-web/src/app/console/_components/shell-sidebar.tsx`). The
   rail and the list column are removed.
2. **Its top names the organization the page is in** with its tile, and
   opens a menu of the caller's organizations, the current one checked,
   and the way to join or create another; a + beside it leads there
   too. On the Store it names the Store.
3. **Under it a search field opens the command palette,** showing the
   shortcut, ⌘K on a Mac and Ctrl+K elsewhere. The palette keeps what
   it finds: the organization's sections, its bots, people, groups and
   projects by name, the page's actions, the organizations and the
   theme, every one reachable by keyboard. Where the sidebar is a sheet,
   the sheet closes as the palette opens, so one dialog is up at a time.
4. **The organization's menu is a tree of ADR-0354's entries,** in
   ADR-0354's order. Each entry's row opens its page; an entry with
   lists under it has a chevron that unfolds them in place, shown on
   hover and while unfolded, turned down when unfolded, and absent on an
   entry with nothing under it. The entry that holds the page on screen
   is always unfolded, and what the person unfolds elsewhere is kept for
   each organization apart. One row is marked as the page on screen, the
   page's own; the organization at the top is marked as the current
   organization and not as the page. The Chat row carries the unread
   count over every conversation, shown only above zero. Unfolding slides the
   list in and is still where the person asks for reduced motion.
   Addresses and the browser's back are unchanged.
5. **The sidebar's foot holds the account by name, the Store and the
   app's settings.**
6. **The console's pages are set at a normal density:** a page title of
   28 pixels, a section title of 16 pixels semibold, table rows of 48
   pixels under a 40 pixel header.
7. **Home names under the organization how many bots and people it
   holds, then shows its bots as cards,** failing ones first, four at
   most, each with its one state and a link to All; then the caller's
   groups. Needs you is left out while garam has no work items. An
   organization with no bot shows in the bots' place New bot and
   inviting a member alone.

## Consequences

- A person sees where they are in the menu itself, and moves between
  two entries in one click.
- An organization is named in full at the sidebar's top, so two are told
  apart by name.
- The palette is found from the screen and stays the way to anything
  not in the menu.
- Cowork's own pages are listed under Cowork on the Cowork route alone,
  where they are read; the palette does not search them.
- ADR-0260's rail and its "‹ name" row go; its menu entries, Admin's
  rule and the sheet on a phone stand, the sheet now behind a top bar.
- The desktop's shell is decided apart
  ([ADR-0261](./0261-the-desktop-shell-is-a-rail-of-spaces-a-drill-down-list-column-a-tab-bar-and-a-floating-chat-dock.md));
  the owner asked that it go the same way, which is not decided here.
