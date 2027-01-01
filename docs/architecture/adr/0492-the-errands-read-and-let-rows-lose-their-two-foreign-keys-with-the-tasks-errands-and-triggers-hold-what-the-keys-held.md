# ADR 0492: The errand's read and let rows lose their two foreign keys with the task's errands, and triggers hold what the keys held

> Status: accepted, built; amends
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 16: the migration in which the two foreign keys go)
> Date: 2027-01-01

## Context

ADR-0467 decision 16 keeps what a conversation read
(`cowork_errand_reads`) and which pages its owner let it have
(`cowork_errand_pages`) as Cowork's, by the task's ID, and drops their
foreign keys to `cowork_nodes` and `cowork_errand_questions` "in the
move's migration". An errand over a task is built before the move is. It
reads and asks under a task's ID and a task's question, which the keys
refuse, so it cannot be built or tested while they stand.

A key does two things: it deletes a row with its parent, and it refuses a
row whose parent is gone or is being deleted. A server of before this
migration runs beside the new one while it is rolled out, and puts rows
in with no more care than the key asked of it.

## Decision

1. **The two keys go in the migration that adds `task_errands`**, and not
   in the move's.
2. **Triggers hold both halves, in the database**, so that a server of
   before is held as well. A row put in holds its parent
   `FOR KEY SHARE` until it is there, and is refused under the key's name
   where there is none: a task or a page for a read, either errand's
   question for a page that was let.
3. **A row goes with the last of its parents.** A read's ID may be a
   page's and a task's both, and so may a question's ID, as the move
   keeps them. A task's deletion keeps the reads of a page that still has
   an errand of before, and a page's deletion keeps those of a task that
   is there. Two such deletions at once wait for one another.
4. **Each trigger is the side's whose table it writes or guards.** Those
   on `cowork_errand_reads` and `cowork_errand_pages`, and those that
   delete from them when a row of `cowork_nodes`, `cowork_errand_questions`,
   `tasks` or `task_errand_questions` goes, are Cowork's. Those that end
   an errand of a task, and mark the task with what was asked and
   answered, are the base's. The base's Go names no table of Cowork's.
5. **The way back makes the keys again** and first deletes the rows they
   would refuse. Those are of errands over tasks, which go with their
   tables, so no conversation goes on that needed them.

## Rejected alternatives

- **Keep the keys until the move, and build the errand's pages then.**
  The move would put into use code that no test had run against the
  database it runs on.
- **Check the parent in the server's queries alone.** A server of before,
  still running during a rollout, would put rows in unchecked.
- **Two columns, one for each kind of parent, each with its key.** The
  move copies an errand under the page's ID, so one row has both parents,
  and the way back goes on with the page's.

## Consequences

- Dropping the keys locks four tables for a moment:
  `cowork_errand_reads`, `cowork_errand_pages`, `cowork_nodes` and
  `cowork_errand_questions`. The migration gives up after five seconds of
  waiting, and is run again.
- A row put in under an ID of neither kind is refused as before.

## Signs the decision was wrong

- A row is found whose parent is gone.
