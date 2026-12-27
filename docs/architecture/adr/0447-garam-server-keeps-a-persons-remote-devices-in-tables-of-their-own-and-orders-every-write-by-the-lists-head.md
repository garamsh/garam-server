# ADR 0447: A person's remote devices are kept in tables of their own, and the list's head orders every write

> Status: accepted
> Date: 2026-12-27

## Context

garam ADR-0447, ADR-0457 and ADR-0459 decide that a person's devices
keep a signed list of each other and send each other sealed envelopes,
and that garam carries them unread. `specs/remote-devices/spec.md` of
garam says what a relay does (§11) and its limits (§12). This record is
how garam-server holds that.

## Decision

1. **The domain is `internal/device`**, and its tables are `remote_*`.
   No other table changes.
2. **A document is kept as the bytes that were signed**, beside its
   signature. What garam has to ask of one is kept in columns written in
   the same transaction: `remote_devices` holds what the entries say of
   each device ever listed.

   | Table | Holds |
   |---|---|
   | `remote_lists` | the head of a person's list: its ID, last sequence and hash |
   | `remote_list_entries` | the entries |
   | `remote_devices` | each device ever listed, the removed ones too |
   | `remote_key_documents` | the newest key document of a device |
   | `remote_approvals` | the open approval and its parts, for two minutes |
   | `remote_envelopes` | what waits, and the heads of ended `kept` ones |
   | `remote_leavings` | a browser's signed leaving |

3. **The rules are looked at in `internal/device`**, when a document is
   taken. The database holds sizes, the one list and the one approval of
   a person, one `latest` envelope of a pair, and that an envelope is of
   two devices of the list.
4. **Every write of a list's devices locks the list's head row first**:
   an entry, a key document, an envelope taken or deleted. So of two
   entries that name the same one the first is taken, a removal is
   before or after an envelope of the removed device and never beside
   it, and the limits are counted without a race. One person's writes
   go one after another; two people's do not meet.
5. **The session that claimed a device is a column of the device**, one
   device to a session, emptied by the database as the session's row
   goes. A browser's leaving is released by the write that signs it out
   and never by a trigger: a session that only ran out is deleted too,
   and is no sign-out (garam ADR-0457 decision 7).
6. **Every table hangs from `users` by its foreign keys**, so erasing an
   account (ADR-0420) removes its rows with the account's own.

## Consequences

- A new list takes the place of the old by deleting its head, and the
  devices, entries and envelopes go with it.
- The envelopes of one person are taken one at a time.
- What garam knows of a device's name is inside the entry's bytes.

## Signs the decision was wrong

- Sends of one person wait on the head row long enough to be seen.
- A rule needs a member of a document that no column holds, and reading
  the documents again for it costs more than a column.
