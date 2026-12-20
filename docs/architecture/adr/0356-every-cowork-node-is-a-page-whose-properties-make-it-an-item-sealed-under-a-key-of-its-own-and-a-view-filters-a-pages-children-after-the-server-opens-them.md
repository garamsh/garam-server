# ADR 0356: Every Cowork node is a page whose properties make it an item, sealed under a key of its own, and a view filters a page's children after the server opens them

> Status: proposed
> Date: 2026-12-21

Decision (Cupa, for sauce, 2026-12-21): Cowork takes mockup C
(`uiux-review/mockups/cowork/c-hybrid`). Everything is a page; a page
with properties is an item; a page's children are its table, board and
calendar; depth has no limit. This ADR is the design of that model and
of garam#3186's encryption and permissions for it, written as one,
because both decide what a stored page is.

## Contents
- Context
- Decision
- What it supersedes, once accepted
- Consequences
- Rejected alternatives
- Signs the decision was wrong

## Context

- **Cowork is typed nodes in drawers.**
  [ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
  keeps `cowork_nodes` as seven types at a unique path. Only a drawer
  holds nodes, three deep, and its jsonb `drawer` names its children's
  fields and view.
  [ADR-0294](./0294-a-schedule-and-a-to-do-are-nodes-with-fixed-fields-a-bot-assigned-a-to-do-records-its-runs-on-it-and-each-cowork-home-lists-the-persons-own.md)
  gives a schedule and a to-do fixed fields in columns of their own.
  The tree, the search, the backlinks and the "my" lists are SQL over
  plaintext `name`, `body`, `properties`, `schedule` and `todo`
  (`platform/internal/document/postgres/queries.sql`).
- **The owner chose C over A and B** on 2026-12-21. The mockup's six
  scenes show: any page offers 상태, 담당 and 기한 and `+ 속성`; a
  page's children shown as a table (이름, 상태, 담당, 기한, 태그), a
  board by status and a week calendar, with filter and sort; `/` that
  puts a calendar of a page's children in a body; a page dragged into
  another at depth 4; a meeting page with a time, attendees and a chat
  room; 받은 일 and 내 일정 above the tree.
- **garam#3186 decided storage and permissions.** Everything Cowork
  stores is encrypted per document, always. One OpenBao Transit root
  key wraps an organization key kept in our database, and a document
  key is HKDF of the organization key and the document's ID, never
  stored, used with AES-GCM, with a key version per document. The
  search index and backups are protected by volume encryption, and
  there is no encrypted search. Access is IAM alone, decided per
  drawer and per document by Cedar, inheritance being a policy on a
  path.
- **Pages are co-edited through Yjs.**
  [ADR-0338](./0338-an-organizations-pages-and-canvases-keep-their-content-as-yjs-state-run-in-goja-and-a-whole-text-write-is-merged-into-one-update.md)
  keeps a page's body as a `Y.Text` in `cowork_live_states` and
  `cowork_live_updates`, run in goja.
- **Opening is cheap.** Deriving a key by HKDF-SHA256 and opening 1 KiB
  with AES-256-GCM, for 5,000 documents each with its own key, took
  5.9 ms on one core (Go 1.27, `crypto/hkdf` and `crypto/cipher`,
  Ryzen 5 9600X, `go test -bench`, 20 runs).

## Decision

1. **A node is a page.** `cowork_nodes` keeps one row per page, by ID,
   under a parent ID (none for the top) at a position among its
   siblings (a fractional index, so a move writes one row). Its kind is
   `page`, `canvas`, `file` or `chat_room`, which decides only what its
   body is. Any kind holds children, properties and views. Depth has no
   limit, and a move into the page itself or a descendant is refused.
   A page's title is 0 to 100 characters and need not be unique among
   its siblings, so the path goes and a page is named by its ID
   everywhere: the API, a bot's tools, links and the PC's files.
2. **A property is defined on the parent and valued on the child.**
   - A page's sheet holds its children's property definitions (an ID
     that never changes, a name, a kind and, for a select, its options
     with colours), at most 30, and its views. A value is kept on the
     child by property ID, so a rename rewrites no child.
   - **Built-in properties** are defined on every page without a sheet
     entry: `status` (`planned`, `doing`, `waiting`, `review`,
     `done`),
     `assignee` (a member or a bot), `accountable` (a member or a bot,
     the assignee by default, as
     [ADR-0336](./0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md)
     has it), `due` (a day), `when` (a start and an optional end),
     `attendees` (up to 50 members or bots) and `room` (a chat room
     page). These are what 상태, 담당, 기한 and a meeting's header set,
     and the only ones the "my" lists and the wakes read (decision 6).
   - `+ 속성` on a page adds a definition to its parent's sheet, so
     its siblings get the column. A page at the top takes the built-in
     properties alone.
   - A move keeps the built-in values and the values whose ID the new
     parent defines. The rest are dropped, and the version before the
     move keeps them.
3. **Kinds are a closed list that grows by ADR.** The model names
   `person`, `people`, `date` (a day or a time range), `status`,
   `select`, `multi_select`, `number`, `text`, `checkbox` and
   `relation` (page IDs). The first build makes the kinds the mockup
   shows, `status`, `person`, `people`, `date` and `select`, and keeps
   `text`, `number` and `checkbox`, which drawers already hold, so the
   migration drops no value. `relation` is first built as `room`
   alone. A value is checked by its kind on write. The kinds, the
   check and decision 5's filtering live in one Go package of garam,
   `lib/cowork`, which the platform takes by pinned version and the
   desktop's personal store uses too, replacing the copy
   [ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
   decision 1 made.
4. **A view is part of the page's sheet.** A view is `table`, `board`
   or `calendar`, with a filter (conditions joined by and, each a
   property, an operator its kind allows and a value, where a person
   may be "me"), a sort (properties in order, then position), for a
   board the status or a select property it groups by, for a calendar
   the date property it places by, and the properties it hides. The
   first build gives a page one view of each. A body embeds a view of
   any page as a markdown link, `[title](view:<page>/<view>)`, the form
   [ADR-0298](./0298-a-cowork-body-links-a-node-by-id-and-mentions-someone-by-id-as-markdown-links-typed-with-hash-and-at-and-every-node-lists-what-links-it.md)
   gives a node link, which is what `/캘린더` inserts.
5. **A view filters and sorts in the server's memory, after it opens
   the children.**
   - `queryCoworkView` reads one page's children that are not in the
     trash, opens each one's title and properties with its document
     key, keeps what the caller may read (decision 9), filters, sorts
     or groups by `lib/cowork`, and answers 200 at a time. A
     calendar's query names its date range. The cursor is the last
     row's sort values and ID.
   - A page holds at most 5,000 children (`cowork.page_full`), which
     bounds one query to 5,000 openings, 5.9 ms of the measurement
     above, and the rows Postgres reads for it.
   - Nothing the server indexes holds a property value of a page's
     children. A client re-sorts what it holds when a change event
     arrives and reads the server again when it does not hold the row.
   - A filter across the whole Cowork by a property a sheet defines is
     not offered.
6. **Three derived indexes are kept in plaintext, under volume
   encryption, and rebuilt from the pages.** They are derived on every
   write, while the page is open in memory, and nothing reads them
   back as the page.
   - **Search** (`cowork_search`): a `simple` tsvector of the title and
     the body, as garam#3186 decided. A title matches by prefix, so
     `strpos` over a plaintext name goes.
   - **Links** (`cowork_links`): the page and view IDs a body links,
     replacing the index over `body` of migration 000128.
   - **Agenda** (`cowork_agenda`): for each page, each member or bot
     its `assignee`, `accountable` or `attendees` name, with the
     page's `due` or `when` and whether its `status` is `done`. It
     answers 받은 일 and 내 일정 for the whole Cowork, and
     `cowork_wakes` is filled from it and from mentions, as ADR-0295
     has it. It holds no title, body or value of a property a sheet
     defines.
7. **Everything else a page stores is sealed, always.**
   - **Keys.** A space key is 32 random bytes per organization and per
     version, made when the organization is made (and, for an
     organization made before this, on its first Cowork write), wrapped
     by the one Transit key `cowork-root` and kept in
     `cowork_space_keys` (owner GRN, version, wrapped key). A process
     unwraps a version on its first use and keeps it in memory. A
     page's key is HKDF-SHA256 of the space key with the info
     `garam cowork page 1` and the page ID, and is never stored. A
     person's copies of shared personal pages
     ([ADR-0299](./0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md))
     are sealed by a space key the person owns.
   - **What is sealed.** The title, body, properties and sheet of a
     page and of every version; a file's bytes; a page's Yjs state and
     every update; comments, chat room messages and a run's note. Each
     is AES-256-GCM with a random nonce under its page's key, carries
     its key version in its header, and is bound by the additional
     data to its page, its column and its row (the version or the
     revision), so a sealed value moved to another row does not open.
   - **What stays plaintext.** IDs, parent, position, kind, the
     reserved mark, author and editor GRNs, times, version and revision
     numbers, sizes, the key version, pins, room membership, a
     publication's token and decision 6's indexes. A page's size counts
     its sealed bytes.
   - **Rotation.** `cowork-root` rotates by Transit `rewrap` of the
     wrapped space keys. A space key rotates by a new version: writes
     seal under it, and a worker reseals the pages still under an older
     one, after which the older version is deleted.
   - **Deletion.** Deleting an organization deletes its space keys with
     it, and what was sealed under them no longer opens.
   - A deployment without Transit seals with the file key-encryption
     key messaging uses
     ([ADR-0104](./0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)),
     for development and tests; the chart refuses it in production.
8. **Yjs carries a body; the rest is written as fields.**
   - A page's and a canvas's body stays ADR-0338's `Y.Text`. Its state
     and updates are sealed under the page's key; folding opens them,
     merges in goja and seals the result. The node's `body` stays the
     state's text, sealed. A view link in a body is text to Yjs.
   - The title, properties, position and sheet are not in Yjs. A
     property write names only the properties it sets and applies
     over the latest version without a conflict check, since each value
     is replaced whole; the title and the sheet are written over a
     version as ADR-0287 decision 6 has it. Decision 13 says when
     changes make a version.
   - Each such write is announced to the page's stream and to its
     parent's, naming the page and its version, so an open view reads
     what changed.
9. **Access is IAM alone, decided per page.** A page is the entity
   `Iam::Document`, GRN `grn:<org>/iam/document/<id>`, whose parent is
   its parent page or the organization. The platform feeds it on
   create, on move and on purge, and the write answers after the
   policy service holds it. `document.read`, `document.write` and
   `document.manage` apply to a document as well as to the
   organization, so a role linked on the organization keeps reaching
   every page, a policy on a page reaches the pages under it by `in`,
   and a forbid on one narrows it. A share of
   [ADR-0299](./0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md)
   to a principal of the organization becomes a permit on the document
   for `document.read` and the new `document.comment`, or also
   `document.write`, and `cowork_shares` keeps no such row. People and
   bots meet the same rules. A tree, a view and a search answer only
   what one batch of probes allows.
   How a page is written and shared on screen, and the roles, the
   forbid and the team principal it asks of this decision, are garam's
   ADR-0363 decisions 8 and 9.
10. **The trash is a mark, not a drawer.** Trashing sets `trashed_at` on
    the page and keeps its parent, so its access does not change and
    restoring clears the mark. The trash lists the trashed pages whose
    parent is not trashed. `.memory` stays a reserved top page holding
    each bot's page, as ADR-0295 has it, and that page is the bot's
    home of decision 13.
11. **The existing Cowork moves in two steps.**
    - **Reshape, in SQL** (the next free migration, one transaction,
      with a down). A drawer becomes a page whose sheet is its fields,
      each given an ID, and whose views are its view (`list` becoming a
      table), and its template is kept on the sheet. A schedule and a
      to-do become pages with the built-in values of their columns, a
      to-do's runs moving to `cowork_runs`. A value keyed by a field's
      name is rekeyed by its ID. The parent ID is read from the path,
      the title from its last name, and the position from the old order
      by name. A node under `.trash` returns under the drawer it left,
      or the top, marked trashed at its last change, and `.trash` is
      deleted. Versions are reshaped the same way. The search, links
      and agenda indexes are filled from the plaintext, and `path`,
      `drawer`, `schedule` and `todo` go.
    - **Seal, in Go.** SQL calls no Transit, so the platform makes the
      missing space keys and seals each row still at key version 0,
      page by page, in batches, after it starts. A read opens a sealed
      row and reads a row at version 0 as it is, until the next
      migration, written after every deployment reports none left,
      drops the plaintext and refuses key version 0.
    - **The PC's personal Cowork** reshapes its files at the app's
      first start, as
      [ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
      moved documents: a file is named by its title made safe and the
      first eight characters of its ID, the ID in its head being what
      counts. It is kept on the PC and not sealed, as garam#3186 left
      it.
12. **The API changes in garam first.** A garam ADR, numbered when its
    work is dispatched, writes the page, property, sheet, view and
    agenda shapes and `queryCoworkView` into `api/openapi.yaml`, and
    `lib/cowork` beside it; this ADR's server work implements that
    pinned version.

13. **An edit lands at once; versions, marks and limits keep it
    safe.** sauce decided this on 2026-12-21; garam's ADR-0363
    decision 10 is what a client sees of it.
    - **One original.** A page has no draft copy and no suggestion
      mode. Every writer changes the live document of decision 8,
      block by block.
    - **Versions.** An automatic version closes five minutes after it
      opened or once 50 blocks have changed in it, whichever comes
      first. A name may be put on any version by a principal with
      `document.write`; a bot puts one before and after each task.
      A version records its authors and, for each change, the cause:
      the item a bot works on, a restore, or none.
    - **Taking back.** A restore of a page, or of a page and the pages
      under it, to a version or a moment is written as new updates.
      Taking back one principal's changes since a version undoes the
      updates whose origin is that principal and keeps the rest.
    - **Writing marks.** A bot's edit marks the blocks it changes as
      being written by it for three minutes, renewed by each edit. A
      second bot's edit of a marked block answers `retry` with the
      time the mark ends. A person's edit is never refused; the mark
      reaches people as presence.
    - **One edit operation for bots,** answering `applied` with the
      version or `retry`. A bot's updates are batched into one write
      every two seconds at most, and each bot writes at most 60 times a
      minute in an organization.
    - **Notices.** What a page's changes tell a person reaches their
      Inbox as one item per page, replaced while it is unread.
    - **Storage.** Updates are sealed under the page's key (decision
      7), and the folding of decision 8 runs after 500 updates or ten
      minutes without one.
    - **A bot's place.** Its work is ordinary items. `review` on an
      item puts one item in the Inbox of the bot's owner. A bot's home
      page holds its memory, short lines on the page and the detail in
      pages under it, versioned like any page.

## What it supersedes, once accepted

The pull request that accepts this ADR marks each in part:

- ADR-0287 decisions 2 to 5, 7 and 10's paths: types, unique paths,
  drawers three deep, the drawer as schema, the trash as a drawer, and
  search by name.
- ADR-0288's tree read of the whole Cowork, which reads titles by
  opening them and stops at its 2,000 as before, the rest read by
  children.
- ADR-0290 decisions 1 to 3: the copied rules and the file named by
  path.
- ADR-0291 decisions 6 and 7: the type picker and a drawer's views.
- ADR-0294 decisions 1 to 3: schedule and to-do as types with columns.
- ADR-0298's index over the body.
- ADR-0299's shares within the organization.
- ADR-0338 decision 1, on what is stored in plaintext.

## Consequences

- One shape serves notes, tasks and meetings, and a person makes a
  page before deciding what it is.
- Nothing addresses a page by path. A bot's tools, the CLI and links
  name an ID, and a bot finds one by search or by a view.
- A database reader, or a stolen dump without Transit, reads no title,
  body or property value. It reads the tree's shape, who wrote what
  and when, the search index's words, and from the agenda index who is
  assigned or attends what and when, and whether it is done.
- A view costs an opening per child on every query, and a page's
  children are capped at 5,000.
- Every page is an entity in the policy service, and a create, move or
  purge waits for the feed.
- A backup holds the wrapped space keys, so a deleted organization's
  pages open from a backup while `cowork-root`'s version that wrapped
  them is kept. Making them unreadable means expiring those backups or
  rotating the root and deleting its old version.
- The old desktop's organization Cowork keeps working through the
  reshape. The platform keeps answering the node operations garam's
  ADR-0363 deprecates over the reshaped model for ninety days after
  it, their sunset under garam's ADR-0327, so the platform and the
  desktop need not release together.

## Rejected alternatives

- **Keep drawers and typed nodes (B), or a page that only embeds
  databases (A).** The owner chose C.
- **Plaintext property columns indexed by Postgres.** Fast and
  general, and against garam#3186's decision that properties are
  sealed.
- **A blind index (an HMAC of each value).** It answers equality alone,
  never a range or an order, and a status, a day or a member GRN has
  so few values that anyone reading the table recomputes the HMAC for
  each, since the members are in the same database. It hides nothing
  the agenda index shows and costs a key and a column per kind.
- **Order-preserving or order-revealing encryption.** It shows order
  and approximate values and has no vetted Go implementation.
- **Opening in the client.** Clients would hold page keys, or receive
  every child for each view. garam#3186 keeps keys in the server, and
  the web, the desktop, the CLI and every bot would each filter.
- **Decrypting in SQL (pgcrypto).** The key would reach the database
  session and its logs.
- **Scanning every page for 받은 일 and 내 일정.** It opens the whole
  Cowork on each home, growing with it, and a wake still needs a time
  in plaintext. The agenda index holds only what those lists read.
- **Properties in Yjs (a `Y.Map` per page).** Indexing and filtering
  would read Yjs in goja for every write and view, and a value is
  replaced whole, so Yjs merges nothing a field write does not.
- **Unique titles among siblings, keeping paths.** A new page starts
  untitled and two meetings share a name, and enforcing it would mean
  opening every sibling's title on each write.
- **Sealing in the migration.** SQL cannot reach Transit, and a
  migration that called out would hold its transaction on the network.

## Signs the decision was wrong

- A view's 95th-percentile time is above 300 ms, or pages reach the
  5,000-children cap in normal use.
- People ask to filter across the whole Cowork by a property a sheet
  defines, which decision 5 does not offer.
- The owner reads the agenda index as breaking "properties are
  sealed", which would make the scan above, and its cost, the price.
- Two people setting one property at once lose a value they report.
- The feed makes creating a page slow enough to be noticed, or a page
  is read before the policy service holds it.
