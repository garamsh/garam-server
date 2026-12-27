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
   person has it. It holds the new title with a digest of the old one,
   and for each changed run of lines the new lines, and digests of the
   lines they replace and of the line on each side. It holds no saved
   line, no whole page, and nothing of a page with no unsaved change.
2. **A line is known by what it says**, never by its ID: the digest
   leaves out the ID and who wrote or is writing the line.
3. **It is written within a second of a change** and at once when the
   tab is hidden, in a transaction of `strict`
   [durability](https://developer.mozilla.org/en-US/docs/Web/API/IDBDatabase/transaction),
   and deleted as soon as the server holds everything it names.
4. **It is kept in IndexedDB**, one record for each person,
   organization, page and writing tab. In the clear are those four, the
   page's version, the time of the last change, the size and the format
   of the record. The title, the lines and the digests are sealed.

### The key

5. **The server holds one draft key for each person in each
   organization**: 32 random bytes, made at first asking and sealed
   under the organization's space key as a row is
   ([ADR-0425](./0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)).
   `POST /api/orgs/{org}/cowork/draft-key` answers it, `no-store`, to
   the signed-in session of that member alone: no bot and no API key.
   The row goes when the membership, the account or the organization
   goes, which leaves every record still in any browser unreadable.
6. **The browser holds the key in memory alone**, as a
   [non-extractable](https://www.w3.org/TR/WebCryptoAPI/) key, fetched
   when a page of the organization is first opened and dropped at
   sign-out, at another account's sign-in and with the tab. Each write
   seals with AES-256-GCM under a fresh 96-bit IV, bound to the person,
   organization, page, tab and format.
7. **Nothing is ever stored in the clear.** Where the key or the store
   cannot be had, the writing stays in memory and the page says it is
   not kept on this computer.

### When it goes

8. **It is deleted** when the server has the writing; at sign-out, which
   waits for the deletion before it leaves; when the console loads for
   another account, for every record of another account; and when a
   page or its organization answers 403 or 404, or the person's role on
   the page is below edit. In the last case the words are read into
   memory first and shown once, to copy or discard, as writing on a
   lost page is now. A 401 or a 503 deletes nothing: the session
   lapsed or the server is unwell, and the writing is what this is for.
9. **It is kept seven days** from the last change. Every load of the
   console deletes what is older.
10. **A record holds 1 MiB at most and an origin's records 10 MiB.**
    Past either, or past the browser's quota, the change is not kept
    and no other record is deleted for it. The page's save state says
    "Too large to keep on this computer", and the warning before the
    tab goes stands as now. Writing that is kept and not yet saved says
    "Kept on this computer".

### Sending it again

11. **A tab holds a [web lock](https://developer.mozilla.org/en-US/docs/Web/API/Web_Locks_API)
    named for itself while it lives.** A record whose tab's lock is
    free is left over. One tab takes it over, under a lock on the
    record, and in one transaction writes it as its own and deletes the
    old one. Two tabs on one page write two records and never restore
    each other's.
12. **It is put back when the page is opened again**, onto the page as
    read then, and sent by the path a live change takes. Cowork also
    lists the pages that hold unsaved writing, to open or discard, and
    sends nothing for a page that is not opened.
13. **Where the page's version is the record's**, every run goes back
    where it was. Otherwise a run is placed only where the lines it
    replaces stand once, or, for an insertion, where the line before it
    stands once; a moved line is placed whole or not at all. A title
    goes back where the page's title is still the one it replaced.
14. **What already stands is not sent.** A run whose new lines are
    where they belong is dropped, which covers a write the server took
    and whose answer never arrived. A write the server answers
    `document.no_change` counts as kept.
15. **What cannot be placed is never guessed at.** It is shown with its
    page to copy or discard, and nothing overwrites another writer's
    line. A page in the trash and a page lost to the person are
    answered the same way. A moved page keeps its ID and needs nothing.

### The desktop

16. **The desktop app has the same gap and takes the same record and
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

- The record holds no unchanged line, and none once the write is taken.
- Stored bytes contain neither the title nor a line; a record moved to
  another person, page or organization does not open.
- The key is refused to another member, a bot, an API key and a person
  removed, and is gone with the membership, account and organization.
- Sign-out, another account, 403, 404 and a view role each leave no
  record; 401 and 503 leave it.
- A record of eight days and one past a size limit are deleted and not
  kept, and the page says so.
- Restored over the same version, over lines added by another, over the
  line another changed, over a write already taken, over a trashed and
  a moved page: the result is what decisions 13 to 15 say, and no line
  appears twice.
- Two tabs restoring one left record send it once.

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
