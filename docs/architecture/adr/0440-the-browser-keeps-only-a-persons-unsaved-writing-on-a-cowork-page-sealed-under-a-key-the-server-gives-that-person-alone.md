# ADR 0440: The browser keeps only a person's unsaved writing on a Cowork page, sealed under a key the server gives that person alone

> Status: accepted
> Date: 2026-12-27

## Contents

- Context
- Decision
- Alternatives
- What is protected and what is not
- Building it
- Consequences
- Signs the decision was wrong
- Errata

## Context

A Cowork page shows a change at once and writes it behind, one write at
a time over the page's version. The code is garam's
`lib/design/src/cowork/page/use-page.ts`, which the console and the
desktop app both run. A change the server has not taken is held in
memory alone. The console warns before the tab goes, and the desktop
writes what it holds before it closes; neither helps where the tab or
the process is killed, or the machine loses power.

A page's words are sealed on the server
([ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)).
A copy kept in a browser to survive a power cut must not undo that for
longer than it has to. Working offline is not the aim.

Two facts of the current design shape the answer. The console's port
gives a page's lines their IDs as it reads them, since a Markdown body
carries none, so an ID does not survive a reload. And a write carries
the whole body over the version it was made over, so what is sent after
a reload has to be made from the page as read then.

## Decision

### What is kept

1. **Only what the server has not taken**: of a page's title and body,
   the difference between the page as last read and the page as the
   person has it. While a conflict is open, the page as read is the one
   the conflict was found over and the person's side is theirs, under
   that page's version. The record holds no saved line as text, no whole
   page, and nothing of a page with no unsaved change.
2. **A line is the Markdown one line of the editor is written as**, as
   the body is sent, so one read as it was, a file's and a hidden one
   keep what they say. Two lines are compared without the number of a
   numbered list and the title a link to a page shows, never by ID.
3. **The difference is runs of lines.** A run is the new lines; digests
   of the line before it, of the lines it replaces and of the line
   after it, the page's start and end counting as lines; and where it
   stood. While a write is out, the record also digests what the run
   replaces on the page as that write would leave it, and the lines
   before and after are ones neither the write nor the person changed.
   A new title goes with digests of the title read and of the one sent.
4. **It is written within a second of a change**, when a write goes out
   and at once when the tab is hidden, in a transaction of `strict`
   [durability](https://developer.mozilla.org/en-US/docs/Web/API/IDBDatabase/transaction),
   and deleted as soon as the server holds everything it names.
5. **It is kept in IndexedDB**, one record under a random ID. In the
   clear are the ID, the person, the organization, the page, the page's
   version, the time of the last change, the size and the format of the
   record. The title, the lines and the digests are sealed.

### The key

6. **The server holds one draft key for each person in each
   organization**: 32 random bytes, made at first asking and sealed
   under the organization's space key as a row is
   ([ADR-0425](./0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)).
   The pair is unique, so two first askings are answered the same key.
   The table is sealed again by a rotation and opened row by row by
   `garam cowork check`, as the other sealed tables are.
7. **`POST /api/orgs/{org}/cowork/draft-key` answers it**, `no-store`,
   to the signed-in session of that member alone: no bot, no API key and
   no suspended member. The row goes when the membership, the account or
   the organization goes.
8. **The browser holds the key in memory alone**, as a
   [non-extractable](https://www.w3.org/TR/WebCryptoAPI/) key, fetched
   when a page of the organization is first opened and dropped at
   sign-out, at another account's sign-in and with the tab. Each write
   seals with AES-256-GCM under a fresh 96-bit IV, bound to the record's
   ID, the person, organization, page and format.
9. **Nothing is ever stored in the clear.** Where the key or the store
   cannot be had, the writing stays in memory and the page says it is
   not kept on this computer.

### When it goes

10. **It is deleted** when the server has the writing or the person
    discards it; at sign-out; and when the console loads for another
    account, for every record of another account. Sign-out tells every
    tab, which drops its key and writes no more; a record is written
    under a shared lock that sign-out takes alone before it deletes, and
    it leaves once the deletion is done.
11. **Lost access deletes it once it is confirmed.** A refusal can pass:
    a page the policy feed has not carried yet is refused
    ([ADR-0373](./0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md)).
    A record goes when its page, its organization or the draft key
    answers 403 or 404, or the role on the page is below edit, twice at
    least a minute apart. Between the two it is neither sent nor shown
    from the store. Writing on a page open when it is lost is shown once
    from memory, to copy or discard, as now. A suspended member is
    refused, so their records go the same way. A 401 or a 503 deletes
    nothing: the session lapsed or the server is unwell, and the writing
    is what this is for.
12. **It is kept seven days** from the last change. Every load of the
    console deletes what is older. A record of a format the build does
    not know is left until then; one of a known format that does not
    open under the key answered is deleted.
13. **A record holds 1 MiB at most and an origin's records 10 MiB.**
    Past either, or past the browser's quota, the change is not kept
    and no other record is deleted for it. The page's save state says
    "Too large to keep on this computer", and the warning before the
    tab goes stands as now. Writing that is kept and not yet saved says
    "Kept on this computer".

### Sending it again

14. **A record is never copied.** The tab that made it holds a
    [web lock](https://developer.mozilla.org/en-US/docs/Web/API/Web_Locks_API)
    named by its ID while it lives. A record whose lock is free is left
    over: the tab that opens its page takes the lock and writes on in
    that record. Several of one page are put back oldest first, the next
    after the server has taken the one before.
15. **It is put back when the page is opened again**, onto the page as
    read then, and sent by the path a live change takes. Cowork also
    lists the pages that hold unsaved writing, to open or discard, and
    sends nothing for a page that is not opened.
16. **One rule places a run.** Where the page's version is the record's,
    the run goes where it stood. Otherwise it goes where the line before
    it, what it replaces (as read, or as the write then out would have
    left it) and the line after it stand next to one another exactly
    once. A run whose new lines already stand between those two lines,
    once, is done and is not sent, which covers a write the server took
    and whose answer never arrived. A title goes back where the page's
    is the one read or the one sent.
17. **The body goes back whole or not at all.** Where one run has no
    place, none is put in, so a moved line is never doubled or lost.
    Nothing is guessed at and nothing writes over a line that changed.
18. **What has no place is shown with its page**, to copy or discard,
    and its record stays until then; what is typed afterwards goes in a
    record of its own. A record is deleted only when its title and its
    body are each saved or discarded. A page in the trash is answered
    the same way. A moved page keeps its ID and needs nothing. A write
    the server answers `document.no_change` counts as saved.

### The desktop

19. **The desktop app has the same gap and takes the same record and
    rules, with another store.** Its core already seals what a person
    has written and not sent, under a key from the OS keychain, apart
    for each account, the organizations' forgotten at sign-out. Drafts
    go there and not in the webview's storage, and need no key from the
    server. That is decided in garam when it is built.

## Alternatives

- **A key generated in the browser and stored beside the records.** A
  non-extractable key stops a script from reading its bytes and nothing
  else: the specification does not say the key material is kept
  encrypted or away from other programs of the same user. Whoever
  copies the profile copies both.
- **A key for each sign-in session.** A session that ends while the
  machine is off would take the writing with it, which is the loss this
  is to prevent.
- **Keeping the whole page, or the page as last read, to merge with.**
  A simpler merge, and the saved text of the organization at rest in
  every browser that edited it.
- **Placing insertions, replacements and moves by rules of their own,
  as a live merge does.** Without line IDs each rule has a case that
  doubles a line or writes over one; showing the writing has none.
- **The server's merge of an old version's body.** It needs the whole
  body sent, so the whole body kept.
- **An idempotency key on the write.** A new contract for every writer,
  to learn what reading the page already says.
- **Unsent drafts stored on the server.** It does not help where the
  write cannot reach the server, which is when writing piles up.
- **`Clear-Site-Data` at sign-out.** It also clears the person's
  unrelated settings of the console, and the sealed records open for
  nobody else.

## What is protected and what is not

Protected:

- A copy of the disk or profile with no live session of the person
  reads no title and no line.
- The next user of a shared computer, signed in as themself, gets no
  key for another's records, and their first load deletes them.
- A sign-out that never ran its deletion, a member removed and an
  account deleted leave records nothing can open, or none once the
  console loads.

A backup holds the key's row, wrapped, as long as it is kept: deleting
the row does not reach it, and a restore brings the key back.

Not protected:

- Which person wrote to which page of which organization, when and
  about how much is readable from the profile.
- A script that runs in the console's origin, a browser extension with
  access to it, or a program that reads the browser's memory sees the
  words. The same reach reads the pages themselves.
- A shared computer left signed in gives the next user the session, and
  with it the pages and the drafts
  ([OWASP](https://cheatsheetseries.owasp.org/cheatsheets/HTML5_Security_Cheat_Sheet.html)
  advises keeping nothing sensitive where a local user can reach it).
- Nothing is promised to survive. A browser may evict an origin's data
  under storage pressure
  ([quotas](https://developer.mozilla.org/en-US/docs/Web/API/Storage_API/Storage_quotas_and_eviction_criteria)),
  Safari deletes script-written storage after seven days of use without
  a visit
  ([WebKit](https://webkit.org/blog/10218/full-third-party-cookie-blocking-and-more/)),
  a private window keeps nothing, and the last second before a power
  cut may be lost.
- Property values, canvas drawings and comments are outside this.

## Building it

Each line is one pull request. The third and fourth follow the work on
the console's Cowork screens that is under way.

1. garam, `lib/design`: making the difference from two pages and putting
   it onto a page, as pure functions.
2. garam-server, `platform/`: the draft key's table and route, and its
   deletion with a membership, an account and an organization.
3. garam, `lib/design`: a draft store on `CoworkPort`, its use in
   `usePage`, the save states and the list of pages with unsaved
   writing.
4. garam-server, `platform-web/`: the IndexedDB store, the sealing, the
   locks, the sweep, sign-out and account change.
5. garam, desktop: the store in the core, and the close guard leaving
   what it cannot write.

Tests, each seen to fail with its safeguard removed:

- The record holds no unchanged line's text, and is gone once the write
  is taken; one made during a conflict holds the person's side.
- Stored bytes contain neither the title nor a line; a record moved to
  another ID, person, page or organization does not open.
- The key is refused to another member, a bot, an API key, a suspended
  and a removed person; two first askings answer one key; it is gone
  with the membership, account and organization, and a rotation and
  `garam cowork check` reach it.
- Sign-out with a second tab typing leaves no record; another account
  leaves none; one 403 leaves it and two a minute apart delete it, as
  for 404 and a view role; 401 and 503 leave it.
- A record past seven days is deleted, one past a size limit is not
  kept and the page says so; an unknown format stays.
- A write taken whose answer was lost, with more typed after: the line
  stands once. A page with two lines alike, the first removed by
  another: nothing is written over. A moved line whose insertion has no
  place: nothing moves. A numbered list renumbered, a file's line and a
  hidden line come back as they were.
- Two tabs' records of one page, both taken over by one tab, are both
  kept until each is saved or discarded; a record with no place stays
  while the person types on.

## Consequences

- Writing survives a killed tab and a power cut, up to about its last
  second.
- A first open of an organization's page asks the server for one more
  thing. While OpenBao is down and no key is in memory, nothing is kept
  on the computer.
- Some restored writing is shown to the person instead of placed, where
  a live merge with line IDs would have placed it.
- An organization's words are now on the person's machine, sealed, for
  up to seven days.

## Signs the decision was wrong

- People copy restored writing by hand often.
- Writing is reported lost that had aged past seven days or had been
  evicted.
- The draft key route answers errors while pages open.

## Errata

- 2026-12-27 — §Decision 7 names
  `POST /api/orgs/{org}/cowork/draft-key`. The server's route is
  `POST /v1/orgs/{org}/cowork/draft-key`, and the console's proxy drops
  `/api` alone, so a browser asks
  `/api/v1/orgs/{org}/cowork/draft-key`. The decision stands.
- 2026-12-27 — §Decision 5 lists what is in the clear of a record. The
  database holds two things more, both in the clear: the account the
  console last loaded for, which decision 13's deletions read, and each
  first refusal waiting to be confirmed under decision 11, as the
  person, the organization, the page and the time. Neither holds
  anything a person wrote. The decision stands.
