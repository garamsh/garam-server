# ADR 0389: The menu is 260 pixels wide, its Bots and People rows unfold, a phone's drawer lists the entries alone and an unread chat is a dot

> Status: accepted
> Date: 2026-12-22

The owner asked that the console be exactly the screen that was chosen,
and a comparison of the running console with that mockup (C) found the
menu off in its sizes, its Bots, People and Cowork rows, its marks for
unread mail and its drawer on a phone. It amends
[ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
decision 1 in the sidebar's width and decision 4 in the chevron and the
Chat row's mark, and
[ADR-0384](./0384-only-the-menus-current-entry-is-unfolded-and-a-chat-is-a-pane-whose-messages-alone-scroll-with-a-face-on-every-bot-and-the-reason-no-answer-came.md)
decision 1 in what a phone unfolds. Their other decisions stand.

## Context

- **Two rows of the menu led nowhere further.** Bots and People opened
  their page and listed nothing under it, so one bot or the reader's own
  membership was a page and a click away.
- **A phone's drawer repeated its pages.** The list under an entry is
  what that entry's page shows, and in a drawer it pushed the other
  entries off the screen.
- **A number on a filled circle drew more than it said** beside a list
  of conversations.

## Decision

1. **The sidebar is 260 pixels wide** from 768 pixels up. Its rows are
   32 pixels on an 18 pixel icon, and the top bar below 768 pixels is
   52 pixels, which `--spacing-topbar` in
   `platform-web/src/styles/shell.css` holds for the bar and for what
   fills the pane under it.
2. **Bots unfolds to All bots and then each bot** by its face and state,
   the ones in trouble first. They are read as the row unfolds and again
   at each page.
3. **People unfolds to Members and Your membership.** Changing and
   removing a member stay in Admin. The row's Invite is shown to who may
   invite and administer members.
4. **On a phone's drawer Chat, Bots and People unfold nothing;** the
   row opens the page. Cowork's tree and Admin's lists, which no page
   repeats, unfold there as on a wide screen.
5. **The Cowork row has no chevron.** It carries a + that makes a page,
   for who may write, and a menu that holds the trash. While a page is
   open its own row is marked and Cowork's is not.
6. **An unread chat is a blue dot,** on the Chat row and on each
   conversation, its count said to a screen reader. The inbox's count is
   a number in gray.
7. **The search field reads "Search", in Korean 「찾기」.**

## Consequences

- How many messages wait in a conversation is no longer seen, only
  heard by a screen reader.
- An organization with many bots has a long list under Bots; All bots
  stays at its head.
- Unfolding Bots asks the server for the bots' states, which no other
  menu row does.
