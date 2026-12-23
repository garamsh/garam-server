# ADR 0389: An unread chat is a dot, and a new chat is chosen in a dialog

> Status: accepted;
> decision 2's choice of offered bots amended by
> [ADR-0410](./0410-a-new-chat-lists-every-bot-and-choosing-one-already-talked-with-opens-its-chat.md)
> Date: 2026-12-23

The owner asked that the console be exactly the screen that was chosen,
and a comparison of the running chat with that mockup (C) found its
unread marks, its header, its composer and its way to start a chat
drawn otherwise. It amends
[ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
decision 4 in the Chat row's mark. Its other decisions stand.

## Context

- **A number on a filled circle drew more than it said** beside a list
  of conversations.
- **A new chat took the whole pane.** The bots to start one with were a
  page of rows in place of the chat, with no way to search them and no
  way back but the menu.

## Decision

1. **An unread chat is a dot,** on the Chat row while it is folded and
   on each conversation, its count said to a screen reader. It is the
   design package's `UnreadDot`, which the desktop draws.
2. **A new chat is chosen in a dialog** over the chat, at the foot of a
   phone as a sheet. The bots not yet chatted with are found by name or
   place, one of them is chosen, and Start chat opens its conversation.
   A bot the search hides is not chosen. The dialog's address is
   `?new=1`, and leaving it goes back to the chat.
3. **With no conversation at all the pane lists the bots itself,** as
   before: there is nothing for a dialog to lie over.
4. **A phone's Chat page carries the search button above its list.**

## Consequences

- How many messages wait in a conversation is no longer seen, only
  heard by a screen reader.
- The mockup's star on a conversation and its attachment button are not
  drawn: the server holds neither.
