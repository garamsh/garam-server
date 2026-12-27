# ADR 0457: A person's photo is drawn again by the server, and read by those who share an organization

> Status: accepted
> Date: 2026-12-28

## Context

A person is shown by the first letter of their name. The profile screen
lets them set a picture, and lists of members show it. A picture a
person uploads carries what their camera wrote into it, a place among
it, and a picture's header can declare far more pixels than its bytes
suggest.

## Decision

1. **The upload is one square picture**, JPEG, PNG or WebP by its own
   bytes, of at most 2 MiB and 2048 pixels a side. The size the header
   declares is read before any pixel, and a larger one is refused
   undecoded, as is a JPEG of more than 20 scans. A process decodes four
   uploads at once and answers 503 to the next.
2. **What is kept is drawn by the server**: the upload decoded, scaled
   to 512 pixels on white and written as JPEG. The uploaded bytes are
   never stored, so none of their metadata is.
3. **The object lives in the store Cowork files live in**
   ([ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)),
   under `photo-` and the photo's address. The sweep of Cowork files
   run by hand also lists and deletes an object so named that no row
   names, as a restore or a migration taken back leaves.
   Where a deployment names no store, setting and reading answer 503.
4. **The object is sealed under a key of its own**, as a file is
   (ADR-0385): 32 random bytes kept in the row, sealed under the
   person's space key, and the picture sealed with them and bound to
   whose it is and to its address. One put at another photo's address
   does not open. A rotation of the space key seals the 32 bytes again
   and moves no object.
5. **The address is 128 random bits, new with each picture.** A browser
   keeps a photo and asks before showing it again, with the address as
   its `ETag`, so one removed, or no longer the asker's to read, is not
   shown.
6. **Read by its person and by an active member of an organization they
   are in.** Every other case is one 404, so an address does not tell
   whether a photo is there.
7. **One table says which object is whose.** Its row is written before
   the object is stored. A replaced or removed photo's row is left
   nobody's and loses its key, and so is an erased account's, by the
   foreign key, with the space key itself going with the account.
   Nothing reads a row of nobody. Its object is deleted as soon as the
   change or the erasure is done, and a sweep every hour tries again
   what that did not delete.
8. **New photos are taken only where the deployment says so**
   (`api.photoUploads`, off by default). `GET /v1/me` says whether, so a
   screen offers no upload. A photo already set is read and deleted
   either way.
9. **No photo is fetched from a sign-in provider.**

## Alternatives rejected

- **The bytes in the store unsealed**: whoever reads the store or its
  backups would see every face in the deployment.
- **The bytes in PostgreSQL**: the deployment already names a store for
  bytes, and every list of members would carry the table's weight in
  its backups.
- **A signed address of the store**: it is read by whoever holds it,
  and membership could not be asked at reading.
- **Keeping the upload beside the drawn picture**: it keeps the
  metadata this decision removes.

## Consequences

- A deployment with no store has no photos.
- An object outlives its change or its account only where deleting it
  failed, unreadable meanwhile and for less than a day while the store
  answers.
- Whoever reads the store sees how many photos there are, their sizes
  and times, and no picture.
- A photo's orientation is what the client drew: a turn said only in the
  upload's metadata is lost with it.

## Signs the decision was wrong

- People upload from a client that does not crop, and are refused.
