# ADR 0385: A Cowork file is sealed in pieces under a key of its own in an S3 store, its room is reserved before it is sent, and the files in the database move one at a time

> Status: accepted; supersedes in part
> [ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
> (decision 8: a file's 8 MiB, its place in `cowork_files` and its
> share of the 1 GiB),
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decision 7: a file's bytes are sealed under a key of the file, which
> the page's key seals) and
> [ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
> (decisions 3 and 6, for a file's bytes); amended by
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (the store's port is below Cowork and has a read that streams; not
> built) and, in decision 3, by
> [ADR-0479](./0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
> (a piece of a file whose size is not known yet)
> Date: 2026-12-22

garam's ADR 0387 has Cowork take any file, in parts, and says what a
client sees. This says where the bytes are kept, how they are sealed,
counted, deleted and moved out of the database.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **A file is one sealed value in Postgres.** `cowork_files` keeps up to
  8 MiB beside its page, and all of an organization's Cowork counts
  against 1 GiB. garam's own database volume is 2 GiB.
- **A replaced file is gone.** A version of a file page keeps no bytes.
- **A value sealed whole is opened whole.** A video or a large PDF is
  read by range.
- **A rotated space key seals every row again** (ADR-0379 decision 6).
- **Two `serve api` processes run at once**, and an upgrade rolls them
  ([ADR-0178](./0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)).

## Decision

1. **The bytes go to an S3-compatible store behind one port.**
   - Settings name the endpoint, region, bucket, key prefix and
     credential files. Four calls are used: `PutObject`, `GetObject`,
     `DeleteObjects` and `ListObjectsV2`, all of which
     [RustFS
     lists](https://docs.rustfs.com/en/administration/protocols/s3).
     No bucket versioning, lifecycle rule, multipart upload or
     server-side encryption is relied on.
   - An object's name is the prefix and a random ID, new for every
     write and never written twice. It names no organization or page.
   - Postgres keeps, for each file, its page, exact size, sealed key,
     sealed name, sealed type and state, and for each piece its number
     and object ID.
   - **A file has a name of its own**: the one given when its upload
     starts, sealed beside its key and type. It picks among the text
     formats and is what a download is saved as. A page's title changes
     to the new file's name only where it equals the old file's name. A
     file kept without a name, in the database or by a request that
     names none, is downloaded under its page's title, and replacing it
     leaves the title.
2. **Without a store, no new file is taken.** An upload is refused with
   `cowork.files_unconfigured` and `getCoworkUsage` says so, so a client
   offers none. Files already in the database stay readable. The rest of
   the Cowork is untouched.
3. **A file is sealed in pieces of 4 MiB, one object each.**
   - **A part of an upload is a piece.** The server checks its length,
     seals it and stores it. Nothing is written in plaintext, to the
     store or to a disk.
   - **A file has a key of its own**, 32 random bytes, kept in its row
     sealed under the page's key as every other value of the page is.
     A rotation then seals those 32 bytes again and moves no object. A
     `rewrap` changes only how the space's key is wrapped, and seals no
     value of a page again.
   - **The page's ID is decided when an upload starts** and kept on the
     upload's row, since the page's key comes from it. A new page has
     its ID before it exists, and its finish makes the page of that ID.
   - **A space's key stays while a file needs it.** A file's row names
     its organization and the version of the space's key it is sealed
     under, with a foreign key to `cowork_space_keys` that refuses the
     deletion of that version. The sealing finds the row by those two
     and joins no page, since a file has none until its upload finishes.
     The other sealed tables are found through their page, and a version
     no row is found under is deleted ten minutes later: without this, a
     rotation during an upload would leave a file nothing opens. An
     organization's deletion takes its files' rows and its keys in one
     statement, so the foreign key is `NO ACTION` and not `RESTRICT`.
   - **A piece is bound to its place.** It is AES-256-GCM with a random
     nonce, and the additional data names the file, the file's exact
     size, the piece's number, the count of pieces and the object's ID.
     Pieces are numbered from 0, and an empty file has none.
     A piece moved, repeated, left out, taken from an earlier try or
     from another file does not open. The size is fixed when the upload
     starts, so the count is known before the first piece.
   - **A range opens the pieces it touches** and sends each after it
     opened. A piece that does not open ends the answer short of its
     length, and is logged by ID.
   - A process takes 16 parts or files at once that are being sent to
     it, and 16 more that it is sending, so neither way can exhaust its
     memory or hold up the other. One person or bot has 4 of one way,
     a bot's counting against its owner too, and one organization half of
     them; past a share the answer is 429
     `cowork.pieces_held`, and past the 16 it is 503, both with
     `Retry-After`. A piece has one minute to cross the network, and the
     next is read once it has left, so a slow reader holds its place and
     no more. A download ends a minute after its first piece is asked
     for, plus a second for every 256 KiB of its answer: a reader slower
     than that is cut off and takes it up again by a range, so no place
     is held for the hours a piece a minute would allow.
   - A process keeps the last 16 pieces it opened for a range, 64 MiB,
     for a minute: a PDF is read many times over in the same pieces.
     Who may read is still decided on every request.
4. **Room is reserved when an upload starts.**
   - A file is at most 500 MiB, and an organization's files 10 GiB. Both
     are settings. What pages say keeps its own 1 GiB, which protects
     the database.
   - The reservation is the upload's own row, written with the exact
     size while the organization's row is held, so two uploads never
     take the same room.
   - **One person or bot does not reserve the organization's room.**
     Their unfinished uploads reserve at most a quarter of the files'
     limit, past which the answer is 429 `cowork.uploads_room`; one
     file larger than that is allowed alone. Whoever started an upload
     can cancel it with its page closed to them or gone, and so can an
     owner or an admin of the organization. No list shows them the
     uploads of others: they cancel one whose ID they were given, and the
     rest lapse. A whole file sent in one
     request, which holds no room past the request, counts against
     neither this nor the limit of uploads open at once.
   - **Whatever the store may still hold is counted**, once: the files
     of pages, of versions and of the trash, uploads not finished at
     their whole size, and every object waiting to be deleted, until the
     store has confirmed it is gone. Sending and deleting over and over
     therefore fills an organization's own room and not the disk.
   - **A bot's upload is one write** of the 60 a minute it has
     ([ADR-0380](./0380-every-change-to-a-page-is-a-row-of-its-own-versions-gather-them-a-revert-and-a-take-back-are-new-changes-and-a-bot-edits-blocks-by-their-line-breaks-id.md)),
     counted when it starts. Its parts, its finish and its cancel are
     not counted: 500 MiB is 125 parts.
   - A refusal, `cowork.files_full`, says the room `left`, how much of
     deleted files is `returning` and when the first of it does, so a
     client can say that a deleted file's room comes back after seven
     days. `cowork.file_size` says the limit. Lowering a setting deletes
     nothing.
5. **An upload that is not finished is cleared away.** It lapses 24
   hours after its last part. Every `serve api` process clears lapsed
   ones once a minute, taking rows as ADR-0379's worker does. The page
   is made only when the upload finishes, so none is left empty.
   Finishing reads the first piece to decide the file's type.
6. **Deleting is recorded with the rows, and done after them.**
   - A file goes when no page and no version names it: at a purge, at a
     cancelled or lapsed upload, or with its organization. Its key goes
     in that transaction, so nothing opens it from then on.
   - The same transaction lists its objects for deletion, with their
     organization and size, by a trigger, so no path forgets them. The
     worker deletes them from the store seven days later, a setting. A
     database restored within that time finds its files.
   - **What was never part of a page is not kept the seven days.** The
     pieces of a cancelled or lapsed upload, and what a stopped move
     stored, are due at once. No page or version names them, so a
     restored database loses at most an upload to start again, and
     keeping them would hold room for nothing.
   - **A piece still being written waits for the store's time limit.** A
     cancel can overtake the call that stores a piece, and an object
     deleted before it is there would stay with no row to name it. A
     piece in the state `writing` is therefore due once the limit of
     that call has passed, and is counted until its deletion is
     confirmed.
   - **A piece sent again takes the place of the one before.** The
     earlier object is deleted before the new one is stored, and two
     sends of one piece do not run at once. A piece therefore never
     takes room twice, and an upload into the last of the room can still
     be resumed. Where the deletion fails, the send is refused and tried
     again.
   - An object
     [already gone counts as deleted](https://docs.aws.amazon.com/AmazonS3/latest/API/API_DeleteObjects.html).
   - A piece's row is written before its object, so a process that stops
     between the two leaves a row to clear and not an object nobody
     knows.
   - `garam cowork files sweep` lists objects under the prefix that no
     row names and that are older than seven days. It deletes them only
     when told to. It is not automatic, since a restored database or a
     shared prefix makes a live object look unknown.
7. **What the store holds is not the browser's to reach.** No address or
   credential of the store leaves the server. Every byte passes `serve
   api`, which decides `document.read` on each request, so access taken
   away ends with the next one. The view host of garam's ADR 0387 is
   served by `serve api` too, by its `Host`. Its addresses are kept as
   hashes in Postgres, so any process answers them.
   - **The view host may share the console's site**, so the console's
     cookies are closed to it by name. Read at commit
     `d3bf0baeb78b0f514d626a8e9f6c37937d3a43d3`:
     - the session cookie is `garam_session`, set by `setCookie` in
       `platform/internal/api/auth.go` and by
       `platform-web/src/app/auth/callback/route.ts`;
     - the sign-in cookie is `garam_sign_in`, set by
       `platform-web/src/app/auth/sign-in/route.ts`;
     - both name no `Domain`, and are `HttpOnly` and, over TLS,
       `Secure`. Neither has the `__Host-` prefix, so another host of
       the site could set one of the same name.
   - They become `__Host-garam_session` and `__Host-garam_sign_in`, the
     second with the path `/` the prefix asks for. The old names are not
     read beside them, which would undo it, so everyone signs in once
     more. A deployment without TLS keeps the names without the prefix,
     since a browser refuses it there. The language and time zone
     cookies stay as they are: they decide words and hours alone.
     The view host is not set before this is served.
   - **The names change in one release of the API and both webs.** The
     web takes the session cookie's name from garam's TypeScript SDK and
     the API holds its own, so an SDK taken up alone would sign everyone
     in again and again. The SDK's change is a commit of its own in
     garam, and only the change here that renames the API's cookie moves
     the pinned SDK to it.
8. **A version names its file, and a version that names none says
   nothing about it.**
   - A page and each of its versions hold the file's ID. Versions made
     before this release, or by an earlier server after a rollback, hold
     none. That is read as "not recorded" and never as "no file".
   - Taking a page back to such a version takes its text and properties
     back and **keeps the file it has now**. Read as no file, it would
     drop the only name of the present file, whose bytes would go seven
     days later.
   - The file's ID is part of what makes two states of a page the same,
     beside its type and size, when a page is taken back and when a
     change is announced. Two files of one type and size are two files.
9. **The files in the database move once a store is set.**
   - The upgrade reads both places and changes nothing. The operator
     sets the store after every `serve api` process is of that release,
     which starts the move. A process that has no store yet answers 503
     for a file in one, and never "no file".
   - Each `serve api` process takes one file at a time, opens it, seals
     and stores its pieces, reads them back, and then in one transaction
     names the new file on the page and on the row of its current
     version, and deletes the old row. A file replaced meanwhile is left
     to the new one, and what was stored for it is cleared as an
     unfinished upload is.
   - A read looks for the page's file in `cowork_files` and then in the
     store. A move and an upload delete the row there, so one that is
     there is the latest: an earlier server wrote it after a rollback.
     The move therefore stops at any point with every file readable, and
     the row left is the only record of what is still to do. A moved
     file counts towards the files' limit even past it.
   - `garam cowork status` and a gauge say how many are left. A later
     migration drops `cowork_files` and refuses to while a row is in it.
   - A server from before this release says a moved file is missing, and
     the file is back with the newer server. Two rules above are what
     keep it meanwhile: the foreign key of decision 3 stops that server,
     which does not know the files' rows, from deleting a key they need
     after a rotation, and decision 8 keeps the file over the versions
     it made. A version whose key is refused deletion stays until the
     newer server has sealed its files again.

## Rejected alternatives

- **The page's key straight on the pieces.** A rotation would read,
  seal and write every object of an organization again, up to 10 GiB,
  and the old key could not go until it ended. What is given up: a
  rotation does not renew a file's own key, so someone who had already
  opened that key keeps it. Uploading the file again replaces it.
- **An address the store signs, for the browser.** It would outlive
  access taken away, and serve sealed bytes nobody there can open.
- **Small files in the database where no store is set.** Two writers and
  two limits for good, for a deployment that needs one container more.
- **S3's own multipart upload.** Its parts other than the last are
  [at least 5 MiB](https://docs.aws.amazon.com/AmazonS3/latest/userguide/qfacts.html),
  its half-done state is in the store and not in the database, and a
  range would still need the pieces' bounds.
- **Counting only what a page can still show.** Sending 10 GiB and
  deleting it, again and again, would fill the disk within the seven
  days.
- **Deleting a purged file's objects at once.** It needs no count, and a
  database restored from an hour ago would name files that are gone.
- **One digest over the whole file.** A range could not be checked
  without reading it all; the bound pieces already fix order and count.

## Consequences

- A deployment needs a store, a bucket, a credential for it and a backup
  of it. A backup of the database without the bucket restores no file.
- A file's bytes pass `serve api` twice, in and out, and take its
  memory a piece at a time.
- An organization at its limit that empties its trash waits up to seven
  days for the room.
- The limit is an organization's. How many organizations a disk holds is
  the deployment's to watch, and a deleted organization's objects stay
  their seven days with nobody's room to count against.
- Losing a file's row or its page's key loses the file, as with a page.
- Whoever reads the store sees how many pieces there are, their sizes
  and times. Whoever can write to it can destroy a file and not alter
  one unnoticed.
- `left` tells a member who may upload how much their organization
  holds, which `getCoworkUsage` tells them already.

## Signs the decision was wrong

- `serve api` runs out of memory, or its other calls slow, while files
  are sent.
- A sweep finds objects no row names after ordinary use.
- The gauge of files left in the database does not reach zero within a
  day of the store being set.
- A version of a space's key stays long after a rotation, or a file does
  not open for want of one.
- A deployment asks for files without running a store.
- A PDF or a video waits noticeably on 4 MiB pieces where it reads a
  few bytes.
