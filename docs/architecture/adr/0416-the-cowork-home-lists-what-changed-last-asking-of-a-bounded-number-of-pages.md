# ADR 0416: The Cowork home lists what changed last, asking of a bounded number of pages

> Status: accepted, built
> Date: 2026-12-24

The server's side of garam ADR-0415.

## Context

By garam ADR-0415 the Cowork and a person's documents open on the pages
that changed last, each with the page above and who changed it, drawn by
one screen for the web and the desktop. The page list answered the pages
under one parent, or the trash. Listing the whole tree to sort it would
ask the policy service about every page of an organization to show
twenty.

## Decision

1. **`GET /orgs/{org}/cowork/pages?recent=true` answers the pages that
   changed last, the latest first**: 20, or `pageSize` up to 50, with no
   token, since it is a first screen and not a way through the tree. It
   takes neither `parent` nor `trashed`, and an errand is refused it.
2. **It holds no page that is no work of its own**: none in the trash or
   the bots' memory, no task or page under one, no file under a page, and
   no drawer. All but the drawers are left out in the query; a drawer is
   told apart by the sheet, as the screens tell it.
3. **It asks about at most three batches of the size asked for**
   (`readableRecent`). Each batch is asked at once, what the caller may
   not read is dropped and the next is read, so a caller who may read
   little of what changed lately is shown fewer rows, never a longer
   wait.
4. **`parentTitle` is set only where the caller may read the page
   above**, asked once for the distinct parents. A withdrawn right is
   gone from the next answer: nothing is kept between two.
5. **Index `cowork_nodes_recent`** (migration 000213) holds the pages
   outside the trash by organization and time of change.
6. **The console draws `lib/design`'s `CoworkHome`** on the
   organization's Cowork home, with the caller's schedules and to-dos
   above the list, and on the pages shared with the person. The home's
   rows carry no menu; the tree beside them has it.

## Consequences

- The page list gains a query parameter and a field, both optional, so a
  desktop of 0.1.0 to 0.1.3 reads what it read.
- The console's list of the top pages with a menu on each row goes.
- What is shared with a person says whose it is and when it changed. What
  they may do with it is said on the page.
