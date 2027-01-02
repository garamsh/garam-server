# ADR 0493: What a send that did not go said is deleted 30 days after it ended

> Status: accepted; amends
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (what a send keeps)
> Date: 2027-01-01

## Context

A send holds its addresses, subject, text and copies of its attachments.
One that was refused, that lapsed or that failed reached nobody, so
nothing outside garam refers to it, and no decision said how long garam
keeps it. A send that was ended had an unknown outcome and may have
reached its recipients. ADR-0476 decision 22 has spam deleted 30 days
after it came.

## Decision

1. What a `refused`, `lapsed` or `failed` send said is deleted 30 days
   after it took that state: its addresses, subject, text and reply
   address, and the copies of its attachments.
2. The send stays with everything else its row holds: its state and
   times, its thread, its bot and the address it was from, who asked in
   its run, why it waited, its size, its count of attachments and the
   mail service's ID of it. Who pressed on it stays in the
   organization's record of changes. As keyed digests, these stay too:
   each address that was counted against a limit, the request, so that
   the same ID with another request is still refused, and the
   participants of its thread, among them the recipients of a send that
   was handed to the service and, while the thread stays, the sender of
   spam that was deleted from it. None of these has a term.
3. A send that is `sent`, `returned`, `unclear` or `ended` is not deleted
   for its age. `ended` comes from `unclear` alone.
4. Spam is deleted 30 days after it came, with its attachments, as
   ADR-0476 decision 22 says. Spam that a send not yet settled answers
   stays until it is settled. A thread left with neither an email nor a
   send goes with it.
5. A read of a send whose content was deleted says when, and does not
   answer its content as empty.
6. A delivery report that comes late finds the organization by the send,
   which this never removes.

## Consequences

- Nobody can read or send again what was refused, lapsed or failed more
  than 30 days ago.
- A company's export holds the record of such a send and no file of it.
- The rows are committed before an object leaves the store, by the list
  of objects to delete that email already has.

## Signs the decision was wrong

- People ask for the words of a send that did not go after the 30 days.
- A report about a send that did not go needs its addresses.
