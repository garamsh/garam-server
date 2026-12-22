# ADR 0356: Every Cowork node is a page whose properties make it an item, sealed under a key of its own, and a view filters a page's children after the server opens them

> Status: accepted; superseded in part by
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (decision 7, for a file's bytes, which a key of the file seals) and
> by
> [ADR-0401](./0401-a-cowork-drawer-is-a-page-at-the-top-whose-sealed-sheet-is-marked-and-the-mark-changes-nothing-of-who-may-do-what.md)
> (decision 4, for the kinds of view and what a view sorts by)
> Date: 2026-12-21

Decision (Cupa, for sauce, 2026-12-21): Cowork takes mockup C
(`uiux-review/mockups/cowork/c-hybrid`). Everything is a page; a page
with properties is an item; a page's children are its table, board and
calendar; depth has no limit. This ADR is the design of that model and
of garam#3186's encryption and permissions for it, written as one,
because both decide what a stored page is. sauce then decided, on the
same day, that every document is always sealed and that a page's
properties are inside the seal: no index the server keeps holds a
title, a body, a property value or a link in plaintext, and filtering
and sorting open the documents the caller may read and run in memory.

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
  stored, used with AES-GCM, with a key version per document. Backups
  are protected by volume encryption. Access is IAM alone, decided per
  drawer and per document by Cedar, inheritance being a policy on a
  path. garam#3186 left a search index under volume encryption; sauce's
  decision above takes it back with the other plaintext indexes.
- **Pages are co-edited through Yjs.**
  [ADR-0338](./0338-an-organizations-pages-and-canvases-keep-their-content-as-yjs-state-run-in-goja-and-a-whole-text-write-is-merged-into-one-update.md)
  keeps a page's body as a `Y.Text` in `cowork_live_states` and
  `cowork_live_updates`, run in goja.
- **Opening is cheap.** Deriving a key by HKDF-SHA256 and opening 1 KiB
  with AES-256-GCM, for 5,000 documents each with its own key, took
  5.9 ms on one core (Go 1.27, `crypto/hkdf` and `crypto/cipher`,
  Ryzen 5 9600X, `go test -bench`, 20 runs), about 1.2 µs a document.
- **The Cedar schema already has the principals.** `Iam::Team` exists
  and a `User` or a `Bot` is `in` it (`policy/schema/iam.cedarschema`),
  and `document.read`, `document.write` and `document.manage` apply to
  the organization alone.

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
6. **Search, links and the agenda open pages too; the server keeps no
   plaintext index.** Each reads the pages the caller may read
   (decision 9), opens what it needs and decides in memory.
   - **Search** opens the title and the body of each page, newest
     change first, and keeps those holding every word of the query,
     the title by prefix. It answers 50 matches at a time; the cursor
     is the last page read, so a query opens pages until it has 50 or
     reaches the end.
   - **Links.** A write derives the page and view IDs its body links
     and keeps them sealed on the page, beside the body. A page's
     backlinks open that list on each page the caller may read and keep
     those naming it, answering as search does.
   - **Agenda.** 받은 일 and 내 일정 open the built-in properties of
     each page the caller may read that is not in the trash, and keep
     those whose `assignee`, `accountable` or `attendees` name the
     caller, with their `due`, `when` and `status`. Nothing else holds
     who is assigned or attends what.
   - **Wakes.** `cowork_wakes` keeps a page's ID and the minute a wake
     is due in plaintext, since a timer cannot read a sealed time, and
     seals whom it wakes. A row exists only for a wake not yet sent,
     and is deleted when sent, as ADR-0295 has it.
   - Migration 000128's index over `body` and the `strpos` over a
     plaintext name go.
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
   - **What else is sealed.** A page's links (decision 6), whom a wake
     wakes, and the note a change carries (decision 13).
   - **What stays plaintext.** IDs, parent, position, kind, the
     reserved mark, author and editor GRNs, the cause of a change as a
     page or version ID, times, version and revision numbers, sizes,
     the key version, pins, room membership, a publication's token and
     a wake's page and minute. A page's size counts its sealed bytes.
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
   policy service holds it. People, bots and teams meet the same
   rules, and a tree, a view, a search and the agenda answer only what
   one batch of probes allows. How a page is shared on screen is
   garam's ADR-0363 decision 9.
   - **Actions.** `document.read`, the new `document.comment`,
     `document.write` and `document.manage` apply to a document as
     well as to the organization. A role linked on the organization
     keeps reaching every page, and a policy on a page reaches the
     pages under it by `in`.
   - **Roles.** A share names view, comment, edit or manage, and
     becomes one permit on the document for its principal: view is
     `document.read`; comment adds `document.comment`; edit adds
     `document.write`; manage adds `document.manage`. `cowork_shares`
     keeps no row for a principal of the organization. Setting shares,
     publishing, unpublishing and "only those listed" ask for
     `document.manage` on the page.
   - **Teams.** A share may name an `Iam::Team`, written as a permit
     whose principal is `in` the team, so a member added to the team
     gains it and one removed loses it. A team counts as one of a
     share's 50 entries.
   - **The default role.** An organization has one setting, the role
     its members hold on a page nothing else narrows, view, comment or
     edit, edit by default. It is the organization's permit for
     `role-member` on its documents, rewritten when the setting
     changes; owners and admins keep manage.
   - **"Only those listed."** Turning it on for a page writes one
     forbid on the page and the pages under it, for every action, that
     applies `unless` the principal is in the page's listed group, an
     `Iam::Group` the platform keeps of the principals its share names.
     The person who turns it on is listed with manage. A share of a
     page under it names only principals of that group, and Share says
     which are not. Turning it off deletes the forbid and the group.
   - **Never without a manager.** A write that would leave a page
     holding policy of its own with no principal reaching
     `document.manage` on it, through its own permits, those above it,
     or the organization's role where no forbid stops it, is refused
     `cowork.no_manager`. Removing the last such member from the
     organization lists the organization's owner with manage in their
     place, and the audit log records it.
   - **A bot's home.** The platform writes, when it makes a bot's home
     page (decision 10), a forbid on the home and the pages under it
     `unless` the principal is the bot or its owner (ADR-0351). The
     owner sharing the home with the organization narrows that forbid
     to the home's `memory` page and the pages under it, so a bot's
     memory is read and written by the bot and its owner alone, always.
10. **The trash is a mark, not a drawer.** Trashing sets `trashed_at` on
    the page and keeps its parent, so its access does not change and
    restoring clears the mark. The trash lists the trashed pages whose
    parent is not trashed. `.memory` stays a reserved top page holding
    each bot's page, as ADR-0295 has it, and that page is the bot's
    home of decision 13. A home holds one reserved child page,
    `memory`, under which the bot keeps its memory.
11. **The existing Cowork moves in three steps, and no row stays at key
    version 0.**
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
      deleted. Versions are reshaped the same way. `path`, `drawer`,
      `schedule`, `todo` and migration 000128's index go. Every sealed
      column is added beside its plaintext one, and every row starts at
      key version 0.
    - **Seal, in Go.** SQL calls no Transit, so the release that
      carries the reshape makes the missing space keys after it starts
      and seals, page by page in batches of 100, each batch one
      transaction: it writes the sealed columns, sets the key version
      and empties the plaintext ones. Every table of decision 7 is
      sealed this way: pages, versions, live states and updates,
      files, comments, chat room messages, runs, wakes and shared
      copies. Until a row is sealed, a read takes its plaintext, and
      the in-memory reads of decisions 5 and 6 read it the same.
    - **Report.** The platform reports the rows still at key version 0
      per table, as a metric and on the organization's admin status,
      and logs once when none are left.
    - **Drop, in SQL** (a later migration, written after every
      deployment reports none left). It checks first and stops with
      the count where any row is at 0, so a deployment that skipped
      the sealing release halts there and loses nothing. It drops the
      plaintext columns and makes key version 0 a violation of a
      check constraint, after which nothing reads plaintext.
    - **Going back.** The reshape's down applies only while no row is
      sealed. The sealing release carries `garam-server cowork unseal`,
      which writes the plaintext back and sets version 0, for an
      operator who must go back before the drop; after the drop the
      only way back is a backup.
    - **The PC's personal Cowork** reshapes its files at the app's
      first start, as
      [ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
      moved documents, and seals them at the same start. Its space key
      is 32 random bytes kept in the OS keychain (Keychain, Credential
      Manager or the Secret Service), and a page's key is derived from
      it as decision 7 has it. A file is named by its page's ID, since
      a title is sealed, and holds the ID and the key version in a
      plaintext header and the rest sealed. Search, views and the agenda
      open the files in memory as the platform does.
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
    - **Who and why.** Every change, a Yjs update or a field write,
      records the principal who made it, the time and its cause: the
      item page a bot works on, the version a restore returns to, the
      principal and version a take-back undoes, or none. A writer may
      add a note of up to 200 characters, sealed. A version lists the
      changes it holds, so its authors and causes are read from it.
    - **Restoring.** A page goes back to a version or a moment whole:
      its body as Yjs updates that turn the live text into that
      version's, and its title, properties, sheet and views as one
      field write of that version's values. Restoring a page and the
      pages under it does the same for each, trashes the pages made
      under it since, and takes out of the trash those trashed since;
      a page moved out of the subtree since stays where it is. A
      restore asks for `document.write` on every page it changes, and
      is one change with versions of its own.
    - **Taking back one principal.** Taking back a principal's changes
      since a version keeps everyone else's. In the body, goja replays
      the updates since the version with Yjs's undo tracking that
      principal's updates alone, and writes the undo as new updates.
      For a title, a property value, a sheet entry or a view, a field
      that principal changed last goes back to its value before the
      principal's first change since the version; a field someone else
      changed after stays, and the answer names it.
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

## What it supersedes

Each is marked superseded in part by this ADR:

- ADR-0287 decisions 2 to 5, 7 and 10's paths: types, unique paths,
  drawers three deep, the drawer as schema, the trash as a drawer, and
  search by name.
- ADR-0288's tree read of the whole Cowork, which reads titles by
  opening them and stops at its 2,000 as before, the rest read by
  children.
- ADR-0290 decisions 1 to 3: the copied rules, the file named by path
  and kept in plaintext.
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
  body, property value, link or word of a page. It reads the tree's
  shape, who changed what and when, and the minute each pending wake
  is due.
- A view costs an opening per child on every query, and a page's
  children are capped at 5,000.
- Search, backlinks, 받은 일 and 내 일정 cost an opening of every page
  the caller may read, growing with the Cowork. At the measured 1.2 µs
  a page, 100,000 pages are about 120 ms of one core for properties
  or links, and search adds the bodies' bytes; Postgres reads every
  one of those rows for each query.
- Every page is an entity in the policy service, and a create, move or
  purge waits for the feed.
- A page restricted to those listed is out of reach of the
  organization's owners and admins unless they are listed, and a
  member's removal hands its last manager's place to the owner.
- A backup holds the wrapped space keys, so a deleted organization's
  pages open from a backup while `cowork-root`'s version that wrapped
  them is kept. Making them unreadable means expiring those backups or
  rotating the root and deleting its old version.
- On the PC, losing the keychain entry loses the personal Cowork; an
  export (ADR-0299) is the copy that survives it.
- The old desktop's organization Cowork keeps working through the
  reshape. The platform keeps answering the node operations garam's
  ADR-0363 deprecates over the reshaped model for ninety days after
  it, their sunset under garam's ADR-0327, so the platform and the
  desktop need not release together.

## Rejected alternatives

- **Keep drawers and typed nodes (B), or a page that only embeds
  databases (A).** The owner chose C.
- **Plaintext property columns indexed by Postgres.** Fast and
  general, and against sauce's decision that properties are sealed.
- **Plaintext search, link and agenda indexes under volume
  encryption.** Each is cheap to keep while a page is open on write,
  and each would hold a page's words, its links, or who is assigned
  or attends what and when, which sauce's decision puts inside the
  seal. Where the cost above is measured past the signs below, the
  measurement goes to sauce, not into an index.
- **A blind index (an HMAC of each value).** It answers equality alone,
  never a range or an order, and a status, a day or a member GRN has
  so few values that anyone reading the table recomputes the HMAC for
  each, since the members are in the same database.
- **Order-preserving or order-revealing encryption.** It shows order
  and approximate values and has no vetted Go implementation.
- **Opening in the client.** Clients would hold page keys, or receive
  every child for each view. garam#3186 keeps keys in the server, and
  the web, the desktop, the CLI and every bot would each filter.
- **Decrypting in SQL (pgcrypto).** The key would reach the database
  session and its logs.
- **Wakes held in each process's memory.** It would keep a wake's time
  sealed, but every replica would open the whole Cowork on start to
  find its wakes, and two replicas would send one wake twice without a
  row to take.
- **Properties in Yjs (a `Y.Map` per page).** Filtering would read Yjs
  in goja for every view, and a value is replaced whole, so Yjs merges
  nothing a field write does not.
- **Unique titles among siblings, keeping paths.** A new page starts
  untitled and two meetings share a name, and enforcing it would mean
  opening every sibling's title on each write.
- **Sealing in the migration.** SQL cannot reach Transit, and a
  migration that called out would hold its transaction on the network.
- **Reading key version 0 for good.** A row the sealing missed would
  stay plaintext with nothing to show it; the drop migration's check
  is what proves none is left.

## Signs the decision was wrong

- A view's 95th-percentile time is above 300 ms, or pages reach the
  5,000-children cap in normal use.
- Search, backlinks, 받은 일 or 내 일정 take more than 1 s at the 95th
  percentile in an organization, which is when the cost above goes to
  sauce with its measurement.
- People ask to filter across the whole Cowork by a property a sheet
  defines, which decision 5 does not offer.
- Two people setting one property at once lose a value they report.
- A page restricted to those listed is lost to everyone, which the
  manager rule exists to prevent.
- The feed makes creating a page slow enough to be noticed, or a page
  is read before the policy service holds it.
- A deployment stays at key version 0 for weeks, holding the drop
  migration back.
