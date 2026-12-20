# ADR 0292: A space's menu is Chat, Inbox, Cowork and Bots for the person and Cowork, Products, Bots and People for an organization, with icons from one Lucide set

> Status: accepted; superseded in part by
> [ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
> (the web organization's menu entries and order, and Chat's place in it)
> Date: 2026-12-13

Drafted for #2879, under #2460 and the owner's mockup 14 (screens `01`
to `12` and `18`). It changes the menus of
[ADR-0261](./0261-the-desktop-shell-is-a-rail-of-spaces-a-drill-down-list-column-a-tab-bar-and-a-floating-chat-dock.md)
and
[ADR-0270](./0270-an-organization-space-has-a-chat-with-its-registered-bots-and-a-table-of-the-documents-they-made-and-the-lists-show-the-organization-of-an-item-the-scope-of-a-folder-and-who-is-editing.md)
on the desktop, and of
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md),
[ADR-0274](./0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)
and
[ADR-0277](./0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
on the web.

## Context

The owner decided on 2026-12-13 (#2465) that the menu is Chat · Inbox ·
Cowork · Bots, that an organization adds Products · People, and that
Documents is no longer a menu: documents become Cowork's pages and
drawers (#2890). Mockup 14's space menu draws the person's space as
Chat, Inbox, Cowork and Bots and an organization's as Cowork, Products,
Bots and People, with Admin apart at the bottom. Chat is now a
conversation with a bot the person runs (ADR-0289), and the talk of an
organization's people and bots moves to Cowork's chat rooms (#2885).
The icon board names one Lucide icon for each thing. Both apps already
draw their icons with `lucide-react`, but picked them screen by screen.

## Decision

1. **The person's space lists Chat, Inbox, Cowork and Bots,** in that
   order (`menuOf` in `garam-desktop/frontend/src/shellMenu.ts`). The
   web console has no personal space.
2. **An organization lists Cowork, Products, Bots and People,** in that
   order, in both apps, and Admin apart at the bottom for an owner or
   admin (`menuOf` on the desktop, `SHELL_MENU` in
   `platform-web/src/app/console/_components/shell-menu.ts`). A space
   opens on its menu's first entry: the desktop's rail opens an
   organization on Cowork and the person's space on Chat, and the app
   opens on an organization's Cowork where it opened on Chat. Where the
   decision's words and the mockup differ, the mockup's list is
   implemented and the choice is the owner's (#2879, needs-sauce).
3. **Documents leaves the menu and is opened from Cowork's column,** a
   row at its foot above the bots' memory and the trash, in both apps,
   until #2890 moves the documents into Cowork and removes the screens.
   Its screens, routes, tabs and list column stay as they are.
4. **An organization's Chat leaves the menu.** On the desktop it lists
   the bots the person runs that the organization registered, all of
   which the person's own Chat lists; the dock's "Open in Chat" still
   opens it. On the web the chat dock and its "All chats" open it, and
   its list column stands, until Cowork's chat rooms (#2885) take its
   place. This amends ADR-0274's place of Chat first in the menu, and
   ADR-0277's of Documents second.
5. **Every icon comes from Lucide's set as `lucide-react` ships it** (24
   pixels, stroke 2, round caps), one icon for each thing, as the icon
   board names it: Chat `bot-message-square`, a chat room
   `messages-square`, Inbox `inbox`, Cowork `layout-grid`, Bots `bot`,
   Products `package`, People `users`, Store `store`, Settings and
   Admin `settings`, a drawer `archive`, a page `file-text`, a schedule
   `calendar`, a to-do `square-check-big`, a file `paperclip`, a canvas
   `pen-tool`, the bots' memory `brain` and the trash `trash-2`. The
   desktop's dock button, which opens chats with the person's bots,
   takes Chat's icon. Documents, which the board no longer names, takes
   `files`, apart from a page's.

## Consequences

- An organization's chat is reached by its dock alone until #2885
  lands, so a member who closed every chat finds it there, not in the
  menu.
- #2890 removes the Documents row from Cowork's column with the screens
  it opens, and #2885 the organization's Chat with its dock, without
  touching the menu.
- The menu is a list in one file per app; a later space kind adds its
  own list there, and the tests list the menu of each kind.

## Signs the decision was wrong

- Members of an organization ask where its chat went before #2885
  lands: Chat would then belong back in the organization's menu, as the
  decision's words read it.
