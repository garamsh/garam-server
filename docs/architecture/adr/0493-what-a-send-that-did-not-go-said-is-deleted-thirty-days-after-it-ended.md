# ADR 0493: What a send that did not go said is deleted 30 days after it ended

> Status: accepted; amends
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (what a send keeps)
> Date: 2027-01-01

## Context

A send holds its addresses, subject, text and copies of its attachments.
One that was refused, that lapsed, that failed or that was ended never
reached anyone, so nothing outside garam refers to it, and no decision
said how long garam keeps it. ADR-0476 decision 22 has spam deleted 30
days after it came.

## Decision

1. What a `refused`, `lapsed`, `failed` or `ended` send said is deleted
   30 days after it took that state: its addresses, subject, text and
   reply address, and the copies of its attachments.
2. The send stays: its state and times, its thread, its bot and the
   address it was from. Who pressed on it stays in the organization's
   record of changes. An address that was counted against a limit stays
   as a keyed digest, and so does the digest of the request, so that the
   same ID with another request is still refused.
3. A send that is `sent`, `returned` or `unclear` is not deleted for its
   age.
4. Spam is deleted 30 days after it came, with its attachments, as
   ADR-0476 decision 22 says. A thread left with neither an email nor a
   send goes with it.
5. A read of a send whose content was deleted says when, and does not
   answer its content as empty.
6. A delivery report that comes late finds the organization by the send,
   which this never removes.

## Consequences

- Nobody can read or send again what was refused, lapsed, failed or was
  ended more than 30 days ago.
- A company's export holds the record of such a send and no file of it.
- The rows are committed before an object leaves the store, by the list
  of objects to delete that email already has.

## Signs the decision was wrong

- People ask for the words of a send that did not go after the 30 days.
- A report about a send that did not go needs its addresses.
