# ADR 0244: An agent's event history is kept to its newest hundred and stamped by the database clock

> Status: accepted
> Date: 2026-12-12

Refines [ADR-0243](./0243-an-agent-records-when-each-reported-state-began-and-its-changes-of-state-in-the-database.md)
items 1 and 5. Drafted for the review notes on #2620.

## Context

- Migration 000102's trigger stamped a change of state with
  `NEW.updated_at`, so a writer that moved a state and left `updated_at`
  alone recorded a stale since time. The trigger exists so that no
  writer has to be trusted with the history.
- ADR-0243 left the events unpruned on the ground that an agent has few
  changes. A bot that flaps writes two rows per flap, and nothing bounds
  the table.
- The comment of 000102 says `created_at` is the start a backfilled state
  gets; the statement uses `updated_at`, which is what ADR-0243 item 4
  decides.

## Decision

1. **The trigger stamps a change with the time of the statement**
   (`now()`), for the since time and the event alike. A new row still
   takes `created_at`, which every writer sets. Migration 000103
   replaces the function; 000102 is not edited.
2. **An agent keeps its newest 100 events.** The same trigger deletes the
   older ones when it adds one, ordered as the API orders them (`at`,
   then `id`, newest first). 100 is the most `listAgentEvents` returns
   (ADR-0243 item 3), so nothing a reader can ask for is lost. A count
   rather than an age: a quiet agent keeps its few events indefinitely,
   a flapping one costs a fixed number of rows.
3. **The 000102 comment is left as it is**; migration 000103 states what
   the backfill used.

## Consequences

- The table holds at most 100 rows per agent.
- An event older than the newest 100 is gone for good; it was never
  readable through the API.
- A statement that changes both states of an agent in one transaction
  stamps both with one time; their order among themselves is the order
  of their ids.
