# ADR 0228: A document's Yjs state lives in the hub's database, and a bot edits through the hub's tools over the version it read

> Status: accepted
> Date: 2026-12-11

Drafted for #2479, which reserves no number: 0228 is the next free one
on `dev` and in the open pull requests, which hold 0225 to 0227.

## Context

- **What is built.** The hub keeps each document as one row of the
  local `hub.db`: a title, a description and content in `md`, `html`
  or `txt` of at most 128 KiB, and its author and last editor. The page
  and the bots write it whole, and the last write wins
  ([ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 18,
  [ADR-0221](./0221-a-documents-html-is-kept-to-an-allowlist-in-the-core-and-shown-in-a-frame-sandboxed-of-everything.md)).
- **What the first release asks** (#2460's decisions, #2479). People
  and bots edit one document at the same time and converge, and who is
  editing shows. Documents sit in folders whose rules say who edits
  directly and who only suggests, a new bot suggesting. A small change
  is a suggestion accepted or refused one by one, a big rewrite a draft
  copy applied with its difference; each records the version it was
  written over and is merged into what came after. Every change is a
  version, and any version can be undone. The history tells people
  from bots.
- **What exists to build on.** cowork edits its pages with Yjs: the
  browser holds a `Y.Doc`, the server merges updates through the same
  Yjs bundled into a script its Go core runs in goja, and keeps a
  snapshot and the updates after it
  ([cowork.md](../../../cowork/docs/cowork.md),
  [ADR-0127](./0127-cowork-is-a-service-where-people-and-agents-co-edit-message-and-work-through-tools-an-ai-can-use.md)).
  The desktop hub runs in the app's process over SQLite with one
  connection (ADR-0219 decision 1), with no server to hold rooms.
- **What a bot is.** A bot reaches the hub only through the tools of
  interface 12, one call and one answer each, each answer at most what
  the daemon carries
  ([ADR-0223](./0223-a-bot-lists-the-tools-of-each-connector-it-was-given-under-the-connectors-name-and-the-hub-checks-every-call.md)).
  A model writes a whole text, not a stream of Yjs operations, and it
  reads a document some time before it writes it.

## Decision

1. **A document's content is a Yjs `Y.Text` named `content`, kept in
   `hub.db`**: a state, then the updates after it in order, with a
   revision that moves with every write, folded into the state after
   200 updates. The core merges and reads them through Yjs bundled from
   `garam-desktop/engine/` into a script the Go core runs in goja, as
   cowork does. The latest version's text is kept beside it, so a list
   or a read needs no Yjs.
2. **The page edits live.** An editor joins a document and is answered
   its state, its session and its level; it pushes each update it makes
   and is sent every other session's, through the bindings and the
   core's events. The hub refuses an update from a session that only
   suggests, or one that leaves text a document may not hold, and ends
   that session, whose editor joins again from the hub's state. Who
   is editing is the participants joined, and those who changed the
   document through the hub in the last minute.
3. **A bot never writes Yjs.** It reads a document's text at a version
   and writes through the hub's tools: new content over the version it
   read, a suggestion, or a draft copy. The hub merges each into the
   latest content by the difference between that version and what it
   writes. A stretch the bot changed moves to where it now stands; one
   that others changed since, or a character either side of it, is
   refused with the reason, and the bot reads the latest and writes
   again. The hub then makes the merged text the document's by one Yjs
   update, which every editor is sent.
4. **Every change is a version**: the document as it left it, the
   participant that made it, whether a person or a bot, and how: a
   creation, an edit, an accepted suggestion with who suggested it, an
   applied copy with who wrote it, or an undo. Live edits become one
   version when another change comes, when a session leaves, and when
   the document is read. An undo writes the inverse of one version
   over what came after, under decision 3's rule, and is a version too.
5. **A folder's rules set who edits.** A rule gives one participant
   `edit` or `suggest` in a folder, and the rules at the top cover every
   document. The nearest rule naming the participant, from the
   document's folder up to the top, decides; with none, the author of
   the document and the creator of a folder it is in edit, any other
   person edits, and any other bot only suggests. The same check stands
   for people and bots. Only the owner sets rules, moves documents and
   renames or removes folders and documents.
6. **A suggestion replaces one span of its version**, named by text
   that stands there once or by its span in UTF-16 units, as the page's
   editor counts. A draft copy is a whole text written over its
   version, which its author may write again. Each shows where it now
   stands in the latest content, or that it no longer merges; one who
   edits the document accepts or refuses it, and its author withdraws
   it. Accepting or applying it is decision 3's merge.

Rejected:

- **Bots as Yjs clients.** A model would have to emit operations
  against a state it does not hold, and the daemon carries one call at
  a time; a bot that wrote stale positions would corrupt what people
  typed.
- **Yjs state in files beside `hub.db`.** A document's state and its
  versions, suggestions and rules would no longer change in one
  transaction.
- **A merge that guesses.** diff-match-patch's fuzzy match places a
  change where its context almost matches; a bot's edit would land on
  text someone has just rewritten.
- **Rules on each document.** #2460 decided folders, and a rule per
  document would have to be set on each new one.

## What it supersedes

| Decision | Now |
|---|---|
| ADR-0219 decision 18, "Every participant reads and writes every document" | **Superseded in part:** every participant reads every document; who edits it and who only suggests is decision 5's. |

## Consequences

- An editor that loses the hub, or whose update is refused, starts
  again from the hub's state, and loses what it had not pushed.
- A bot whose change overlaps another's writes it again; the more
  people edit where a bot writes, the more often.
- Versions keep every document's whole text at each change, so
  `hub.db` grows with the number of changes, not their size.
- The Yjs bundle is generated and committed;
  `make -C garam-desktop check-gen` fails when it is not what
  `garam-desktop/engine/` builds.

## Signs the decision was wrong

- Bots' changes are refused often while nobody edits where they wrote.
- Owners undo merged changes that landed in the wrong place.
- Documents' versions make `hub.db` slow to open or back up.
- People and bots need per-document rules that folders cannot express.
