# ADR 0499: No task of before is moved, every organization is marked moved, and the move is removed

> Status: accepted; supersedes
> [ADR-0494](./0494-an-organization-made-from-the-release-that-moves-tasks-is-marked-moved-and-one-whose-rules-no-rule-of-tasks-says-is-not-moved.md),
> and in part
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decisions 17 to 21)
> Date: 2027-01-01

## Context

ADR-0467 decisions 17 to 21 move each organization's tasks and notices
into the base's tables once, with a way back and a release in which both
forms stand, and ADR-0494 says which organizations that takes. garam is
before its first release, and what its old tables of tasks hold is not
needed. The move, its switch, its way back and the old form beside the
new one are code that has to be right and is run once.

## Decision

1. **No task of before is moved.** Nor are its moves, questions,
   answers, notices or errands. A page that was a task stays a page,
   with its body, properties, files, comments and shares.
2. **A migration marks every organization moved**, and the notices of no
   organization. The making of an organization goes on writing its mark.
3. **The move is removed**: the mover, `GARAM_TASKS_MOVE` and
   `api.moveTasks`, the `garam tasks` commands, the held and unopened
   tasks, the refusal of a write while tasks move, and its gauge.
4. **The old operations, the code that stores what they write and the
   old tables are removed**, in a change after this one. No row of a
   page, a comment, a share or the trash is deleted with them.
5. **Until garam's first release, no code carries old data over, reads
   an old form beside a new one, or takes a change of data back.**
   Accounts and sign-in are kept.

### Rejected alternatives

- **Move what there is (ADR-0467, ADR-0494).** It costs the most code of
  the change to tasks, for data nobody needs.
- **Delete the pages that were tasks.** A page's words are not a task's
  alone.

## Consequences

An organization that held tasks of before has none in the new lists, and
no way to have them there again. A deployment does not go back to a
release that kept them. The old rows stay, unread, until the change of
decision 4.

This release is deployed after the one of ADR-0494, with no `api` older
than that one left running: an older one makes an organization without
the mark, which nothing marks later, and its tasks answer nothing.

An organization ADR-0494 left unmoved for its rules is marked too. Its
rules on documents hold for documents and say nothing of tasks, as in
any new organization.

## Signs the decision was wrong

Somebody needing a task of before that its page does not say.
