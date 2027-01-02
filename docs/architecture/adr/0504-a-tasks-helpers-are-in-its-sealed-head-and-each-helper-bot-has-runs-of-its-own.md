# ADR 0504: A task's helpers are in its sealed head and each helper bot has runs of its own

> Status: accepted, built; garam's side of garam ADR-0521 decisions 1 to
> 8; amends
> [ADR-0470](./0470-a-task-keeps-a-row-for-each-change-that-says-who-made-it-when-and-to-which-parts-and-no-word-of-it.md)
> decision 1
> Date: 2027-01-02

## Context

- garam ADR-0521 gives a task up to five helpers who read and ask in it
  and never finish it, each helper bot working in a turn of its own.
- Who is assigned to a task is in its sealed head, and `task_people`
  says of each one in it whether they are a party.
- `task_changes` names the parts of a write from a closed list.
- A run is a row that names its task, and nothing keeps a task to one.

## Decision

1. **Helpers are in the sealed head beside the assignee**, and each is a
   party in `task_people`, so that who reads the task and who it is
   listed to are asked as before. No table names them.
2. **`task_changes.parts` may say `helpers`.**
3. **Each helper who joins or leaves is a move**, `join` or `leave`,
   with whom it names. Who joins has a row of their Inbox by it. A
   helper taken off, and whoever the task is given to from among them,
   is in the record the same way.
4. **A seat is named as a helper only where a bot is in it**, and the
   bot helps. An empty seat, which may be assigned a task, helps none.
5. **A write that leaves a bot nothing to do on a task stops its runs on
   it**, in the write's transaction: done, given on, deleted or taken off
   the helpers. The run that wrote it is left to end by itself. A wait of
   a bot taken off ends with it.
6. **Giving a task on closes the rows that wait for its helpers' bots**,
   so that no helper starts again by itself.
7. **The file of an organization's data names each task's helpers.**

## Alternatives rejected

- **A table of helpers.** It would say in plaintext who works on what,
  which the sealed head keeps for the assignee.
- **One run for a task, with the helpers' work inside it.** A helper
  would act with the assignee bot's rights.

## Consequences

- A task moves its last move when a helper joins or leaves, so a move
  that names an earlier one is refused and read again.
- A task made before helpers has none.

## Signs the decision was wrong

- Helpers are asked for by a query that cannot open every head.
- A helper's turn is found running on a task it was taken off.
- Moves of joining and leaving bury what happened to a task.
