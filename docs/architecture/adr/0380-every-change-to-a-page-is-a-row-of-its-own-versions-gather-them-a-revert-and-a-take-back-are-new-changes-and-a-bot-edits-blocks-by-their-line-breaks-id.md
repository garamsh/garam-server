# ADR 0380: Every change to a page is a row of its own, versions gather them, a revert and a take-back are new changes, and a bot edits blocks by their line break's ID

> Status: accepted; builds ADR-0356 decision 13 and the folding of its
> decision 8; decision 10 superseded in part by
> [ADR-0381](./0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md) (where a notice is read, and what it is of)
> Date: 2026-12-22

Drafted by the worker building S5 of the Cowork pages plan. ADR-0356
decision 13 says what versions, reverts, take-backs, writing marks and
notices are. It leaves open where they are kept, what a page made or
moved since does under a revert, how a rewritten body keeps its block
IDs, and what a notice stores.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **The five operations answered 501.** `listCoworkPageBlocks`,
  `editCoworkPage`, `revertCoworkPage`, `takeBackCoworkPageChanges` and
  `nameCoworkPageVersion` were in garam's API and refused by the
  platform with `cowork.unavailable`.
- **A fold deleted the updates it took in.** Yjs can undo one
  principal's updates only while it can replay them, so a take-back had
  nothing to read past a fold.
- **A whole-text write named no lines.** It was one diff by characters,
  which could end a line break beside a line nobody changed, and with
  it that block's ID.
- **Content is sealed next.** S4 seals what the functions of
  `platform/internal/document/postgres` write, so content kept anywhere
  else would be left out.

## Decision

1. **Every change is a row in `cowork_changes`.** A row names the page,
   the version, the live revision, who made it, when, the cause, a note
   of up to 200 characters, and what the title, the values and the
   sheet it changed held before. No fold and no version joins or
   deletes a row, so each change of a status is read by itself.
2. **An automatic version gathers changes.** Body, property and sheet
   changes, whoever makes them, go into the open version until five
   minutes after it opened or 50 changed blocks. A name closes it.
   Creating, moving, trashing, restoring, reverting and taking back
   make a version each. A chat room's body has no Yjs state, so each
   of its body changes is a version, and a take-back leaves that body
   alone.
3. **Updates outlive a fold.** Folding runs after 500 updates or ten
   minutes without one. It keeps the updates, and keeps the state it
   went on from in `cowork_live_checkpoints` at the first fold and
   every 500 revisions. A version's text is read from the nearest
   checkpoint and the updates after it.
   - Updates and checkpoints are kept for 30 days, the constant
     `document.HistoryLasts`. Every hour each API process deletes what
     is older, one page at a time, and keeps one checkpoint: the state
     the deleted updates made. Kept versions and the rows of
     `cowork_changes` are not deleted.
   - A number that later changes were taken into is read for those 30
     days. After them it is refused, and the kept versions are read
     as before.
4. **A revert.**
   - The page named goes to the version or the moment asked for. The
     pages under it go to that version's moment.
   - A page made under it since goes to the trash, unless it holds a
     page that is older. A page trashed since, by its last trashing,
     comes back. A page moved in or out since stays where it is, and
     no page's place is reverted. A page that was in the trash at that
     moment, by its own trashing or by that of a page between it and
     the one named, stays as it is. The trashings are read from the
     page's versions, whose kinds name them.
   - A moment past the 30 days of decision 3 goes to the last version
     kept at or before it.
   - Values are fitted to the properties the parent defines now, and a
     link to a room that is gone is dropped. A value the page holds
     that no property defines stays, out of sight (ADR-0373).
   - `document.write` is asked on every page it may change, the pages
     under it included. If it would change one that was refused,
     nothing is changed and the answer names no page. A child that
     would lose a value with the sheet alone and may not be written
     keeps it, out of sight, as with any change of a sheet (ADR-0373
     decision 10), and the answer says nothing of it. Decision 5 asks
     the same. It takes at most 2000 pages.
   - No restriction and no share is reverted. A page it puts in the
     trash or takes out of it goes off its public link, as in any trip
     to the trash.
   - The policy service is asked before the transaction. Inside it,
     under the lock that moves and sharing take, the restrictions,
     shares and places of those pages and of the ones above are
     compared with what was asked about. Where they differ the caller
     is asked about again, three times at most.
   - It tells nobody by a notice.
5. **A take-back.** The body is replayed from the version with Yjs's
   undo tracking the principal's updates alone, and the undo is a new
   update. A title, value, sheet entry or view goes back where that
   principal was the last to change it; one changed after by someone
   else stays, and the answer names it. Where a change since that
   version is older than the 30 days of decision 3, or was never kept by
   itself, it is refused with `cowork.history` rather than done in part.
   The replay runs before the page is locked and again if the page was
   written meanwhile; after three times it runs under the lock. A
   replay that fails fails the take-back, and nothing is changed.
6. **A block is a line, named by the Yjs item ID of the line break that
   opens it.** The first line is always `first`. A whole-text write
   moves no line break of a line it keeps. Which line is which is
   decided by the rule of the shared editor's `rereadMarkdown` (garam's
   `lib/design/src/cowork/editor/markdown.ts`, garam#3281): the same
   text, then the same text under another marker, then the most alike,
   and neither of two that are as alike.
   - One case is added. Where the editor's rule picks neither half of
     a line split in two, or neither of two lines joined, the first
     keeps the ID, as ADR-0363 decision 10 of garam says of a split
     and a join.
   - Past 250,000 pairs of changed lines between two kept ones, no two
     are compared, and the changed lines are new blocks. The editor's
     bound is 4,000,000, which one request may not cost a server.
7. **A bot's edit.** `editCoworkPage` names blocks. An edit of a block
   another bot marks answers `retry` with the time the mark ends;
   otherwise it is applied and marks its blocks for three minutes. One
   bot's edits of a page are written together, at most every two
   seconds. At most 100 edits, or 1 MiB of them, wait for a page: one
   past that answers `retry` with a time and no reason. One of more than
   512 KiB that found no room by its bytes has the next turn: until two
   seconds past that time, smaller ones of that bot for that page answer
   the same. A person's edit is never refused for a mark.
8. **A bot writes 60 times a minute in an organization.** The count is
   kept in `cowork_bot_writes`, so it holds across processes. A batch
   of block edits counts once, and any other write counts per request.
9. **The page's stream says more.** Two events join the live update:
   `writing`, with `by`, `blocks` and `until`, and `page`, with a page
   and its version. Neither carries text. They go through the check of
   `document.read` that the stream repeats, and a `page` event of
   another page is sent only to who may read that page.
10. **A notice holds no content.** `cowork_notices` keeps the page, the
    person, who did it, the kind and the time, one row for each page
    and person, replaced by the latest.
    - A person is told when someone else newly mentions them, assigns
      them, or sets an item they answer for to `review`. The owner of
      a bot that sets `review` is told too. Nobody is told of their own
      change.
    - Bot memory pages, reverts and take-backs tell nobody.
    - `listMyOrgMail` opens the title when it is read, after asking
      `document.read` for that person, and leaves out a page they may
      no longer read.
    - The table also takes the kind `done`. Nothing sends it yet.

11. **The bytes of a page are counted as they are written.**
    `cowork_page_bytes` holds one row for each page, with what the
    page, its versions, its history, its comments and its room's
    messages hold. Triggers change it in the transaction that writes or
    deletes those rows, cascades included. An organization's use is the
    sum of its pages' rows, so a write locks the row of its own page
    alone.
12. **A bot's memory has the same past.** The five operations and the
    reads of versions reach a page of a bot's memory for that bot and
    for whoever holds `iam:bot.watch` on it, as its owner does, with
    `document.read` or `document.write` on the page (ADR-0363 decision
    10 of garam). Anyone else is told there is no such page. A revert
    stays under the bot's home page, and the home page itself is not
    changed.
13. **A version names a cause's page only to who may read that page.**
    The rest of the cause is shown.
    Listing and reading versions show a page's values as they were then,
    those of a property taken away since among them, to who may read the
    page; reading the page alone shows only what the sheet above it
    defines now.
14. **Pages are locked from the top down.** A write locks a page `FOR NO
    KEY UPDATE`, which lets the rows that name the page be written. Only
    a delete locks it `FOR UPDATE`.
    - Pages are locked by how deep they are and then by ID. What locks
      more than a page and the one it is under takes the
      organization's lock of decision 4 before any row, the lock
      ADR-0373 has every change of a list take: a revert, a take-back, a
      move, a change of a sheet, the trash, a restore and a delete.
    - A transaction that postgres ends for a deadlock runs again from
      its start, five times at most. Starting a meeting and adding an
      action item lock a room before the page above it and rely on
      that.

## Rejected alternatives

- **Add up the organization's rows at each write.** It needs no table,
  and it reads every update the organization keeps while the page is
  locked.
- **One counter for each organization.** The sum is one read, and every
  write in the organization would wait for the one before it.
- **Count in the store's functions.** It needs no trigger, and a
  cascade, an older replica or a later writer would leave the count
  wrong.

- **Merge the changes of an automatic version into one row.** It is
  smaller, and who set a status, and from what, would be lost.
- **Keep deleting updates at a fold.** Storage stays small, and a
  take-back works only until the next fold.
- **Store the version's whole Yjs state each time.** A version is then
  one read, and a page edited all day stores its body again every five
  minutes.
- **IDs written into the body.** They would survive any rewrite, and
  every export, search and diff would have to take them out.
- **Refuse a person's edit of a marked block.** ADR-0356 decision 13
  says a person's edit is never refused.
- **Store the title in the notice.** The read is simpler, and a title
  is content: it would need sealing, and would stay readable after the
  person lost the page.

## Consequences

- `cowork_node_versions.name`, `cowork_changes.note`,
  `cowork_changes.was` and `cowork_live_checkpoints.state` are new
  content. They are `bytea`, and only the functions of
  `platform/internal/document/postgres` read or write them. The rows of
  `cowork_live_updates` now stay after a fold, so sealing them matters
  for as long as the page exists.
- One principal's changes are taken back for 30 days. What is older
  goes back by version, with what everyone changed since.
- A page's versions and its rows in `cowork_changes` still grow with
  its use, and nothing trims them.
- A change to what a counted column holds, as sealing makes, changes
  the expression its triggers count by too.
- History starts at migration `000185`. A take-back from a version
  whose updates an earlier fold deleted is refused. During a rolling
  deploy a replica of the release before still deletes updates at a
  fold and records no change, so a take-back over those minutes is
  refused too.
- For a moment after a page's sharing changes, the policy service can
  answer from before it. A revert asked for in that moment can change a
  child that was just restricted.
- A change of a sheet, the trash, a restore and a delete wait for a
  revert or a take-back in hand in the organization.
- An editor line with hard line breaks in it is one block in the editor
  and several on the platform. An Enter pressed at the start of a line
  leaves the line's ID on the empty line above.
- The kind of a cause in the API names an item, a revert or a
  take-back. A change with a note and no item is answered as kind
  `edit`, which garam's API is changed to say.

## Signs the decision was wrong

- `cowork_live_updates` and `cowork_live_checkpoints` become most of
  the database.
- A person's unsent words are gone after a revert or a bot's edit
  arrives.
- A bot's edit lands in a line other than the one it read.
- A bot working normally meets the limit of 60 writes a minute.
