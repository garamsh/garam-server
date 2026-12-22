# ADR 0401: A Cowork drawer is a page at the top whose sealed sheet is marked, and the mark changes nothing of who may do what

> Status: accepted; supersedes in part ADR-0356 (decision 4, for the
> kinds of view and what a view sorts by)
> Date: 2026-12-23

## Context

garam ADR-0388 decides the drawer: a top page that lists its files and
pages, made and unmade by a mark on its sheet. This is the server's
part of it. ADR-0356 decision 4 gives a view three layouts and sorts it
by properties and position, neither of which lists files by their
size, kind or last change.

## Decision

1. **The mark is in the sealed sheet.** `sheet.drawer` adds no column,
   table or index. A sheet written without it keeps the page's, so a
   client that does not know it, and the deprecated node's drawer
   write, take no mark off. Only a top page of kind `page` that is not
   the bots' memory is newly marked (`cowork.drawer`, lib/cowork's
   rule); a marked page moved under another keeps its mark and is
   written there.
2. **History holds it** as one entry of the sheet, `sheet:drawer`, so a
   revert puts it back and a take-back leaves standing a mark somebody
   else changed after.
3. **A view may be a `list`**, and a sort may name `.changed`, `.size`
   and `.type`: a file's size and media type, or else the page's size
   and kind. They are read after the children are opened, as every
   value is.
4. **A list of pages and the tree take `withoutFiles`**, which leaves
   out each file under a page and what is under that, so files do not
   fill the tree's bound.
5. **A search under a page reads the IDs under it** by one query over
   `parent_id`, not from the tree, whose first 2,000 pages do not hold
   them all.
6. **The list of pages and the tree answer `drawers: true`.** A client
   offers drawers only where an answer says so.
7. **Permissions are as they were.** A drawer is an `Iam::Document` like
   any page. Moving a page into one is a move under a page, refused with
   `cowork.move_gains` where it gives anybody a higher role (ADR-0373,
   the errata of 2026-12-22), and a drawer shared to those listed is in
   no tree, list, search or backlinks of anyone else.

## Consequences

A sheet's mark is told only to whoever can open the page, and the
database cannot be asked which pages are drawers. A server of before
this answers no `drawers`, and its clients offer none.

While a rollout runs both, a write by a server of before this drops the
mark, one of the title alone too: it writes the whole sheet again and
reads no `drawer` in it. Marking the page again, or reverting that
change, puts it back.
