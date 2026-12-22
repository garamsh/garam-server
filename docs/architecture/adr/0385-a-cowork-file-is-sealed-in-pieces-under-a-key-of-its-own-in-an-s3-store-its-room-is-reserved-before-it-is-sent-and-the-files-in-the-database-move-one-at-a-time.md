# ADR 0385: A Cowork file is sealed in pieces under a key of its own in an S3 store, its room is reserved before it is sent, and the files in the database move one at a time

> Status: accepted; supersedes in part
> [ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
> (decision 8: a file's 8 MiB, its place in `cowork_files` and its
> share of the 1 GiB),
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (decision 7: a file's bytes are sealed under a key of the file, which
> the page's key seals) and
> [ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
> (decisions 3 and 6, for a file's bytes)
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
     sealed type and state, and for each piece its number and object
     ID. The name is the page's title, sealed already.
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
     A rotation or a `rewrap` then seals 32 bytes again and moves no
     object.
   - **A piece is bound to its place.** It is AES-256-GCM with a random
     nonce, and the additional data names the file, the file's exact
     size, the piece's number, the count of pieces and the object's ID.
     A piece moved, repeated, left out, taken from an earlier try or
     from another file does not open. The size is fixed when the upload
     starts, so the count is known before the first piece.
   - **A range opens the pieces it touches** and sends each after it
     opened. A piece that does not open ends the answer short of its
     length, and is logged by ID.
   - A process holds a bounded number of pieces at once and answers 503
     with `Retry-After` past it, so uploads cannot exhaust its memory.
4. **Room is reserved when an upload starts.**
   - A file is at most 500 MiB, and an organization's files 10 GiB. Both
     are settings. What pages say keeps its own 1 GiB, which protects
     the database.
   - The reservation is the upload's own row, written with the exact
     size while the organization's row is held, so two uploads never
     take the same room.
   - Everything kept counts once: the files of pages, of versions and of
     the trash, and uploads not finished. Sizes are the files' own.
   - A refusal says the room left: `cowork.files_full` with `left`, and
     `cowork.file_size` with the limit. Lowering a setting deletes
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
   - The same transaction lists its objects for deletion, by a trigger,
     so no path forgets them. The worker deletes them from the store
     seven days later, a setting. A database restored within that time
     finds its files. An object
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
8. **The files in the database move once a store is set.**
   - The upgrade reads both places and changes nothing. The operator
     sets the store after every `serve api` process is of that release,
     which starts the move. A process that has no store yet answers 503
     for a file in one, and never "no file".
   - Each `serve api` process takes one file at a time, opens it, seals
     and stores its pieces, reads them back, and then in one transaction
     names the new file on the page and deletes the old row. A file
     replaced meanwhile is left to the new one, and what was stored for
     it is cleared as an unfinished upload is.
   - A read looks for the page's file in the store and then in
     `cowork_files`. The move therefore stops at any point with every
     file readable, and the row left is the only record of what is still
     to do. A moved file counts towards the files' limit even past it.
   - `garam cowork status` and a gauge say how many are left. A later
     migration drops `cowork_files` and refuses to while a row is in it.
   - A server from before this release says a moved file is missing. It
     loses nothing, and the file is back with the newer server.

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
- **One digest over the whole file.** A range could not be checked
  without reading it all; the bound pieces already fix order and count.

## Consequences

- A deployment needs a store, a bucket, a credential for it and a backup
  of it. A backup of the database without the bucket restores no file.
- A file's bytes pass `serve api` twice, in and out, and take its
  memory a piece at a time.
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
- A deployment asks for files without running a store.
- A PDF or a video waits noticeably on 4 MiB pieces where it reads a
  few bytes.
