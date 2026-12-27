# ADR 0442: A screen shown before is drawn again from the tab's memory and read anew behind

> Status: accepted
> Date: 2026-12-27

It amends
[ADR-0358](./0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
in decision 3, for the screens named here.

## Context

A screen opened a moment ago waited on the server again, and the shell's
read behind each screen (ADR-0358 decision 3) is a `router.refresh`,
which drops every screen the Next.js router holds. A Cowork page also
waited for what only stands beside its words: its backlinks, its pins,
the teams and whom it is shared with.

## Decision

1. **The Cowork's pages and lists, chat, the Inbox, teams and skills
   are remembered** by the router for half an hour
   (`unstable_dynamicStaleTime`) and drawn again at once.
2. **What is drawn from memory is read anew behind**, by a server action
   that answers that screen alone, so no other remembered screen is
   dropped (`_components/remembered.tsx`). A screen the server has just
   drawn is not read twice. A Cowork page is also read by its own live
   read as soon as it opens.
3. **The shell is read again at most once a minute on those screens**,
   and on every opening elsewhere, as before.
4. **The memory is the tab's.** Nothing of it is written to the
   browser's storage (ADR-0440 stands as it is).
5. **It is dropped at once** where the tab learns that the person was
   refused a page or a screen or that it is not there, where they sign
   out, and where the account or the organization changes, the router's
   own copies with it. Each answer of a remembered screen names whom it
   was read for, so an account changed in another tab is noticed at the
   next answer drawn (`_components/loss.tsx`). A page with writing the
   server has not taken keeps what that writing is put onto.
   A read behind a Cowork page that could not be made leaves the page as
   it is, and the role on it is the one read last.
6. **A Cowork page draws its words first.** The reads beside them are
   not waited for and fill in without moving them.
7. **A Cowork page, an open conversation and the Inbox show their shape
   while they are first read.**

## Alternatives

- **Keeping pages in the browser's database.** Turned down: ADR-0440
  keeps only unsaved writing there.
- **Keeping the refresh of the whole router.** It drops the memory on
  every opening.

## Consequences

- A screen drawn from memory can be out of date until its read answers.
- The shell's counts and marks can be up to a minute old after a move
  between remembered screens.
- A conversation of comments opened inside a page is not named in the
  address: the shared screens do not say which is open.

## Signs the decision was wrong

- People act on what a screen showed before its read answered.
- Words of a page stay on screen after the right to them was taken.
