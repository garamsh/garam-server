# Remote devices

garam carries what a person's devices seal for each other and reads none
of it. What the devices and the relay exchange is
`specs/remote-devices/spec.md` of garam; this document is what
garam-server holds.

## Current decisions

- **The tables, and the lists, key documents, approvals, leavings and
  envelopes, are built; no route serves them yet**
  ([ADR-0447](./adr/0447-garam-server-keeps-a-persons-remote-devices-in-tables-of-their-own-and-orders-every-write-by-the-lists-head.md)).
  They are the `remote_*` tables of `platform/migrations/`, which is
  authoritative for their columns and bounds.
- A person has one list and one open approval.
- Documents are kept as the bytes that were signed.
- `internal/device` takes a list's entries and a key document where
  garam's `lib/remote` takes them; that library is authoritative for the
  documents and the list's rules.
- Every write of a list's devices locks the list's head row first. The
  sweep holds no list: it takes the rows it can have at once and leaves
  the others, so that it waits for none.
- A list is not begun anew with its own first entry.
- An approval's parts are only carried. `internal/device` writes each
  once, keeps the order an approval by numbers has, and takes none after
  the approval ended. An open one begun again keeps its parts.
- A browser's leaving is handed to the other devices only once it is
  released, which also deletes what waits for the browser and what it
  sent. It stays released. One handed in without a session has its
  signature checked against the listed key before the list is held.
- A removed device likewise loses what waits for it and what it sent.
- An envelope is kept only from its sender, between listed devices that
  did not leave, where its form, times and signature hold. Nothing of it
  goes into an error or a log. Of one that ended already a kept head
  alone is kept. What waits is read in pages.
- What waits is bounded: kept ones per recipient, live ones per sender
  and recipient, and both in bytes per account, hosts' and viewers' kept
  apart. `internal/device` is authoritative for the numbers. What ended
  is dropped, then counted and kept, in one transaction under the list's
  lock.
- The heads of ended kept envelopes, held for 30 days, have no bound.
- A session is one device's by a claim the device signed, which
  `lib/remote` reads. The newest claim holds, a removal ends it, and a
  device that left claims none.
- Erasing an account removes all of it.

## Rationale

garam decides the channel
([ADR-0447](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0447-an-owner-talks-with-the-bots-of-their-pc-from-their-other-devices-through-garam-which-carries-only-what-the-devices-sealed-for-each-other.md),
[ADR-0457](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0457-an-approved-browser-talks-with-the-bots-of-the-owners-pc-and-a-bot-without-isolation-is-used-and-known-only-at-its-pc.md)).
One row to lock gives every check of a person's list one order, and a
person's devices are few.

## Open questions

- Which session may begin an approval, the release of a leaving by a
  sign-out, and what runs the deletion of what ended: with the routes.
- How many heads of ended kept envelopes an account may hold: a bound
  would delete one within the 30 days the specification keeps it.
- How an envelope reaches a stream another process holds, and how a
  removal or a released leaving ends the session that claimed the
  device: with the routes.
