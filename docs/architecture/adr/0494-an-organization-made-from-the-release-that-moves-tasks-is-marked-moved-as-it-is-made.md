# ADR 0494: An organization made from the release that moves tasks is marked moved as it is made

> Status: accepted; amends
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (on which organizations the move of decisions 17 and 18 takes)
> Date: 2027-01-01

## Context

ADR-0467 decisions 17 and 18 move the tasks of each organization once,
and decision 21 has the old operations answer 410 from the mark of that
move on. An organization made after the release has nothing to move.
Left unmarked until the mover finds it, it would serve the old
operations for its first minute and could write a task in the old form,
which the move would then carry over.

## Decision

The making of an organization writes its mark in `task_moving`, with the
time it was moved, in the same statement that writes the organization.
Every organization made from that release on starts with its tasks
moved, and none is picked one by one. `garam tasks back` takes the mark
away as it takes every other.

### Rejected alternatives

- **Leave it to the mover.** A new organization would be half old for
  as long as the mover takes to come round.
- **Read the organization's making against the time of the release.**
  Two forms of one fact, and the time would have to be kept somewhere.

## Consequences

A new organization never has a row in the old task tables. The release
before this one, run again after `garam tasks back`, reads it as any
organization that is not moved. A test world that builds the old form
takes the mark away first.

## Signs the decision was wrong

A need to make an organization whose tasks are kept in the old form.
