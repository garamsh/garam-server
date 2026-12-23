# ADR 0276: A registered bot chats through its own credential, and the console shows the chats in a dock and in its list column

> Status: accepted; superseded in part by
> [ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
> (the dock; the chats in the list column stand);
> the bot's chat routes superseded by
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md);
> decision 7's choice of offered bots amended by
> [ADR-0410](./0410-a-new-chat-lists-every-bot-and-choosing-one-already-talked-with-opens-its-chat.md)
> Date: 2026-12-13

Drafted for #2846 and #2847, under #2809 and the owner's mockup 8
(`OChat`). It completes
[ADR-0274](./0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md),
whose Consequences name both as not built, and it amends
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
decision 3 in one place: what the list column carries under Chat.

## Context

ADR-0274 keeps a message to a registered bot with the conversation, but
the bot has no route through which to read it or answer, so a person
writes to a bot that cannot reply from the console. A registered bot
already acts on the platform with a credential of its own
([ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)),
which its owner collects and which reaches its mail and its access
record and nothing else.

## Decision

1. **The bot chats with the same four operations a member does, under
   `/orgs/{org}/registered-bots/{bot}/chat`** and presenting its
   credential: `listBotChats`, `listBotChatMessages`,
   `postBotChatMessage` and `readBotChat`. They answer and take what
   `listChats`, `listChatMessages`, `postChatMessage` and `readChat` do,
   and are the same handlers over who is acting, so a conversation, a
   page, a cursor, an unread count and a read mark are one thing for a
   person and a bot.
2. **The credential is the whole of the bot's authority.** It names the
   bot, so the sender of a post is the bot and a request never names
   one; a credential of another bot or of another organization finds the
   bot not found; a session, the owner's and an administrator's
   included, finds the routes unauthenticated, as ADR-0255 decided for
   the mail. The routes ask no `iam:chat.*` action, since those apply to
   `Iam::User` alone and a bot holds no role in the organization; what
   the bot may do is what the chat lets any participant do.
3. **What the bot sees is what a member sees of their own.** Its direct
   conversations and the groups it is in; a conversation with a
   participant who has left stays readable and closed. A conversation
   between two others is not found by it, and a bot that was never
   written to or by finds nothing.
4. **The credential ends with the registration,** so the bot stops at
   once when its registration ends, and what it said stays in the
   conversation for the member to read, closed.

5. **The console shows the chats in a dock.** Anywhere in an
   organization's pages but the Chat page, a button at the bottom right
   carries the total unread and opens a folded panel of the caller's
   groups and direct chats, each with its unread count and the last
   message under its name. A New chat button opens the chooser on the
   Chat page. The panel searches by name over every chat: opening it
   reads the pages after the first by their cursor, up to twenty of
   fifty, and the search runs over what was read. It closes on Escape
   and on any navigation, and ends in a link to the Chat page. Choosing
   a chat goes to the Chat page with that conversation open; the dock
   holds no thread of its own. It is absent where the organization's
   chat is hidden from the caller.
6. **The list column under Chat carries the conversations.** Groups and
   direct chats, each with its unread count and the open one marked, a
   "+" that opens the new-chat chooser, and "More chats" for older ones,
   read through a server action by the cursor. This is the one place
   ADR-0260 decision 3 is amended: under Chat the column is the list of
   conversations, not the static entries of the menu.
7. **The page keeps the thread and the chooser.** The Chat page draws
   the open conversation and its composer, and where none is open, a
   prompt and the new-chat chooser: the other members, agents and active
   bots not already talked to. The in-page list and its links are
   removed; the column is the list.
8. **The shell reads the first page of conversations and the names
   once,** with the members, agents, bots and groups it already reads,
   and reports it with the rest of the shell data to the dock and the
   column. A caller denied `iam:chat.read` gets none, and a read that
   fails gives none rather than an error in the shell.

## Consequences

- The dock and the column show what the shell read when the page was
  rendered, so an unread count is as fresh as the last navigation and
  not live. A push channel is not decided here.
- A person sees and answers a bot's reply in the same conversation; the
  bot side needs no screen.

## Deviations from mockup 8

The mockup is the owner's and is not kept in this repository, so these
are named against what #2847 asked of it.

- The list column draws no last-message line: its rows are one line
  high so that a long list stays scannable, and the line is drawn in
  the dock, where there are few rows.
- The dock's search stops at twenty pages, a thousand chats; a caller
  with more finds the rest on the Chat page.
- The dock and the column show what the layout read, not a live count
  (Consequences).

## Signs the decision was wrong

- Members open the Chat page only to find the unread, because the dock's
  counts are stale: a live count is then owed.
- The shell's added reads slow the first paint of organization pages
  measurably: the dock then reads its own page on opening.
