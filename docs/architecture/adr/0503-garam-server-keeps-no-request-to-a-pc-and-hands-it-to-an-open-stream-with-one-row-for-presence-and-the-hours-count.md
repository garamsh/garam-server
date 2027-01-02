# ADR 0503: garam-server keeps no request to a PC and hands it to an open stream, with one row for presence and the hour's count

> Status: accepted, built
> Date: 2027-01-02

## Context

garam decides that a signed-in phone asks one of its account's PCs to show
its approval code, that a PC with remote use off holds a stream for such
requests alone, that no request is kept and that a PC takes five an hour
([ADR-0514](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0514-a-signed-in-phone-can-ask-one-of-the-owners-pcs-to-show-its-approval-code.md)).
The request, its answer and the stream that takes it may each be at
another process. A PC with remote use off is in no list, or has no stream
of a device, so the `remote_*` tables of 0447 hold nothing that says it is
on.

## Decision

1. **A request and its answer travel as one notification each**, on a
   channel of their own, whose payload carries them. No row holds either.
   What is sent while a process does not listen is lost, and the asker is
   then answered as by a PC that is off.
2. **`remote_asks` is the one new table**: of a session, that its stream
   for requests is open and when it was last heard of; of a PC, when it
   was asked within the hour. Its rows go with their account. The row of
   a session with a stream goes with that session too; the row that counts
   a listed PC names no session.
3. **A listed PC is asked on its device's stream, and on the stream for
   requests of the session that claimed it where it has remote use off.**
   It is counted as its device in both.
4. **An answer is taken from the stream the request went to**, by that
   session or by the device it claimed, and handed to the request that
   waits. Every other is dropped.
5. **An approval begun for a session keeps it**, and a part of the new
   device's from another session is refused as another device's.
6. **The name a PC is handed is cut to a length and stripped** of control
   and direction characters here, and by the PC again.

## Consequences

- The database learns no request, answer or name that it keeps.
- A process that restarts while a request waits loses it, and the person
  presses again.

## Alternatives considered

- **A row for each request**, read by the stream. It survives a lost
  notification, and garam decided that nothing waits for a PC.
- **Holding the streams in one process's memory.** No table, and a request
  taken by another process finds no PC.

## Signs the decision was wrong

- PCs that are on are answered as off while their stream is held.
