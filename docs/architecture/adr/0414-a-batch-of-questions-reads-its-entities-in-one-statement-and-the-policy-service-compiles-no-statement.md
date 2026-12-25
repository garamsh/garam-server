# ADR 0414: A batch of questions reads its entities in one statement, and the policy service compiles no statement

> Status: accepted; supersedes in part ADR-0402 (decision 3)
> Date: 2026-12-23

## Context

[ADR-0402](./0402-a-batch-of-questions-reads-an-organizations-policies-once-and-is-decided-several-at-a-time.md)
decision 3 has each question of a batch read its own entities. One read
of the inbox asks about every open task three times and about up to 500
done ones once, so it waits for some hundreds of statements, and the
wait grows with the distance to the database. The questions of a batch
name one principal and mostly one organization, which each of those
statements read again.

Reading them in one statement alone gained nothing. PostgreSQL guesses
how many rows a recursive statement reaches, and for 500 pages, which
reach 502 entities, it guessed 50,500. That is over the cost from which
it compiles a statement (`jit_above_cost`), and compiling took 125 ms
of a statement that runs for 5.

## Decision

1. The entities of all the questions of one `Evaluations` request are
   read in one statement: what each question names, and what that
   reaches.
2. A question is decided on what it names and reaches alone, as if it
   had been asked by itself. What only another question of the batch
   reaches is not in front of it, since a policy may name an entity, and
   an answer would depend on what was asked beside it.
3. A batch with a question its caller may not ask is refused before
   anything is read.
4. The service's connections have `jit` off. Every statement of the
   service looks keys up and takes milliseconds.

The entities are read before the policies, as ADR-0402's erratum has it,
and nothing is kept past the request.

## Consequences

- The entities of a batch are of one moment. Two questions of one batch
  no longer find an entity in two states.
- A batch holds one connection while it reads entities.
- The database has to take `jit` as a connection's option. A pooler that
  refuses unknown startup options would refuse the service.
