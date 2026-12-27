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
   undecoded.
2. **What is kept is drawn by the server**: the upload decoded, scaled
   to 512 pixels on white and written as JPEG. The uploaded bytes are
   never stored, so none of their metadata is.
3. **The object lives in the store Cowork files live in**
   ([ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)),
   under `photo-` and the photo's address. The sweep of Cowork files
   deletes only objects named as a file's piece is, so it leaves these.
   Where a deployment names no store, setting and reading answer 503.
4. **The address is 128 random bits, new with each picture.** A changed
   photo is a new address, so no cache shows the old one.
5. **Read by its person and by an active member of an organization they
   are in.** Every other case is one 404, so an address does not tell
   whether a photo is there.
6. **One table says which object is whose.** Its row is written before
   the object is stored. A replaced or removed photo's row is left
   nobody's, and so is an erased account's, by the foreign key; the
   objects of rows of nobody are deleted and then the rows.
7. **No photo is fetched from a sign-in provider.**

## Alternatives rejected

- **The bytes in PostgreSQL**: the deployment already names a store for
  bytes, and every list of members would carry the table's weight in
  its backups.
- **A signed address of the store**: it is read by whoever holds it,
  and membership could not be asked at reading.
- **Keeping the upload beside the drawn picture**: it keeps the
  metadata this decision removes.

## Consequences

- A deployment with no store has no photos.
- An object outlives its change or its account by up to one clearing
  interval, unreadable meanwhile.
- A photo's orientation is what the client drew: a turn said only in the
  upload's metadata is lost with it.

## Signs the decision was wrong

- People upload from a client that does not crop, and are refused.
