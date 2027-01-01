# ADR 0495: A mention in a page's body is asked about as the Inbox takes it, and a share tells those named alone

> Status: accepted; amends
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 13, and on what a set-aside event holds back)
> Date: 2027-01-01

## Context

ADR-0467 decision 13 writes an event in the transaction of the change,
for those who may read alone. Who may read a page is the policy
service's answer. A page's body is written by a save, by a restore and
by the live editor, and none of them can wait for that answer inside the
transaction it writes in. garam's ADR-0475 also leaves open whom a share
tells, and the move of the old notices has to meet the writers of events
without losing one or telling one twice.

## Decision

A mention in a page's body is written for whoever it newly names, and
the taker asks about each before it makes the row. A comment is asked
about before it is written, as decision 13 says. A share of an
organization's page is asked about as it is taken too, since whoever
shares may name one the policy service keeps out.

- **Asked of a body mention.** The page still mentions the reader, and
  the policy service lets them read it. A bot is asked with its owner.
- **A refusal ends the event.** No row is made, and none is made later
  for the same mention.
- **No answer is no refusal, and no failure.** The event is tried again,
  with a wait that grows to an hour, and is never set aside for it. Once
  a question got no answer, the rest of that pass takes only the events
  that need none. The log names the event's number alone. Whoever wrote
  the mention is not told whom it did not reach.
- **The row has no title and no words.** What it shows is read as the
  list is, by the reader's right then.
- **A set-aside event holds back its reader alone.** What follows it on
  its link for the same reader waits, and the other readers of that link
  are told.
- **One row for one place.** A reader holds one row of a comment: an
  event of another kind about it takes the place of the row before.
- **A share tells those it names.** A person or a bot shared with by
  name gets `shared`. A share with a team tells nobody, a changed role
  is no new event, one's own act on oneself tells nobody, and a share
  taken back sends `gone`.
- **`gone` takes back what its place told.** With a locator it takes the
  rows of that place, without one the `shared` rows of the link, and
  with `*` every row of the link, as when a copy is no longer shared or
  its owner's account is erased. One that names no reader reaches
  whoever holds such a row, so one who has since left the conversation
  keeps none.
- **A row's number.** A row of an event is kept by the service that told
  it and the number the service gave it. What moves the old notices into
  rows takes its numbers from the sequence of `cowork_events`, as any
  other number could be one a later event is given.
- **A bot's rows of a copy.** Its owner reads them in the bot's Inbox
  with the page's title, and without the words of what was said on a copy
  the owner may not read, as the notices did.
- **The move's mark.** Events are written for an organization once
  `task_moving.moved_at` is set. Its writers hold
  `pg_advisory_xact_lock_shared` on
  `hashtextextended('garam:notices:' || org, 0)`, so the mover takes
  that key exclusively, after its lock on the organization, before it
  copies the last notices and sets the mark. For events of no
  organization the mark is `notice_moving.moved_at`: its writers lock
  the row shared, and the mover locks it for update, copies and marks in
  one transaction.

### Rejected alternatives

- **Ask in every path that writes a page, before it writes.** The live
  editor learns of a mention only as it stores, so the question would be
  asked inside the transaction or twice over.
- **Ask inside the writing transaction.** A policy service that does not
  answer would hold a page's save.
- **Make the row and hide it.** The Inbox would count a thing its reader
  may not read.

## Consequences

An event of a body mention or a share is in `cowork_events` for a reader
the page may turn out to be closed to, until it is taken. A policy
service that does not answer delays these and what follows them on their
links, and no event on another link. An event that fails for another
reason keeps one reader of one link from being told until somebody
mends it. A right removed between the question and the row is met where
the row is shown.

## Signs the decision was wrong

Events wait an hour at a time while the policy service answers, or a
person is given access after a mention and expects to be told of it.
