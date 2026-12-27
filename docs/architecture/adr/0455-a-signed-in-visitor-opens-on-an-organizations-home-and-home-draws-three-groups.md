# ADR 0455: A signed-in visitor opens on an organization's home, and Home draws what waits for them, what the bots did and the documents that changed last

> Status: accepted
> Date: 2026-12-27

## Context

[ADR-0358](./0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
made Home one row each for the caller's next to-do, next meeting and
last bot message. One row per kind hid how much was waiting, left out
the tasks and questions the Inbox holds, and showed no document. A
signed-in visitor also met the list of organizations first, a screen
that asks nothing of someone who has one organization or returns to the
same one. The design for both was confirmed by the owner on 2026-12-27.

## Decision

1. **`/console` opens an organization's home.** The caller's only
   organization, else the one last opened where they still belong to it;
   only where neither is known does it open the list. It never takes the
   first of several. The list stays at its own address, so going back
   does not send the visitor forward again.
2. **Home draws three groups, each left out when it holds nothing.**
   "Your turn": the tasks and questions the Inbox counts in this
   organization, the to-dos due by today and the next one, and today's
   meetings that have not ended, at most five rows under the count of
   all, of which meetings past the two earliest take only those the
   rest leaves free. "What the bots did": the last message of up to three
   conversations a bot spoke last in, in the bot's own words.
   "Recent documents": the three pages or files that changed last. This
   replaces ADR-0358's decision 5 in what Home shows.
3. **The groups are read side by side, from reads other screens make.**
   Each is drawn when its own reads answer. A refused read holds nothing
   of the caller's; an unanswered one is said and is not counted as
   nothing. With nothing in any group the organization opens on Chat,
   as before.

## Consequences

- A visitor with one organization, or a remembered one, reaches it with
  one screen fewer; another organization is one press away in the
  sidebar.
- Home reads more than it did. A slow read holds back its own group
  alone.
- The redirect to Chat happens once every read has answered, after the
  screen has begun to draw.
- The Inbox's and the to-dos' counting rules are applied on Home too, so
  a change to either is owed here.

## Signs the decision was wrong

- People go to the organization list right after signing in, to open a
  different one from the one they were taken to.
- Home's count of what waits disagrees with the Inbox's.
- Home is slow to fill, or people see it change to Chat under them.
