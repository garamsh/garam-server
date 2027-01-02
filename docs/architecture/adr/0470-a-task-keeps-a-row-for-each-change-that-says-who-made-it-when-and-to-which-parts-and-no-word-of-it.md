# ADR 0470: A task keeps a row for each change that says who made it, when and to which parts, and no word of it

> Status: accepted, not built; adds a table to those of
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> decisions 1, 4 and 6; amended by
> [ADR-0504](./0504-a-tasks-helpers-are-in-its-sealed-head-and-each-helper-bot-has-runs-of-its-own.md)
> in decision 1 (the parts)
> Date: 2026-12-28

garam's ADR-0475 decision 3 says that a task's history says who changed
its title and text and when. This record is the table that history is.
It is decided apart, and first, because the tables of tasks are being
made and a change made before this one is there cannot be recovered.

## Context

- **No table of ADR-0467 says who changed a task's text.** `task_moves`,
  `task_questions`, `task_answers` and `task_comments` name who made
  each. A write of the title, the text, the due time, a link, a reader
  or who is accountable leaves a version and no name.
- **Whoever asked for a task may not have written what it says.** Its
  assignee and whoever is accountable write its title, text and links
  too. ADR-0392 decision 11 held a managing bot's task until somebody
  with the right confirmed what others had written since, by a table
  over pages, `cowork_task_editors`. That table is not built, and
  nothing over tasks takes its place.
- Whether a bot may act for an organization on a task's words is decided
  apart. Whatever is decided needs these facts.

## Decision

1. **`task_changes` has a row for each write that raises a task's
   version, written in that write's transaction.** It is the base's, in
   the list of ADR-0467 decision 1.

   | Column | Says |
   |---|---|
   | `org_grn`, `task_id` | the task; the row goes with it |
   | `version` | the task's version after the write; unique in the task |
   | `by_grn` | the person or bot that wrote; a bot itself and not its owner; none where garam wrote or it is not known |
   | `via` | `person`, `bot`, `errand` or `garam` |
   | `errand_id` | the errand, where `via` is `errand`, as a move has it |
   | `parts` | one or more of `made`, `title`, `text`, `due`, `accountable`, `links`, `readers`, `move`, `question`, `answer` |
   | `at` | when |

2. **Making a task, a move, a question asked or taken back and an answer
   raise the version and have a row too.** So "everybody who changed it
   after this version" is asked of one table. Making a task is `made`
   alone.
3. **A comment raises no version and has no row.** It is material, and
   its own table names its writer.
4. **`task.changed` is read from the rows.** A write of the title, the
   text, the due time or a link is refused where a row after the version
   it names has one of those four. A move or an answer in between
   refuses no edit of the text.
5. **Rows of one writer may be made one.** Where the task's last row has
   the same writer and `via`, and both it and the new write have parts
   among `title`, `text`, `due` and `links` alone, the row may take the
   new version and time and the parts of both. An app that saves as a
   person types then leaves one row. A row of anybody else between them
   keeps them apart.
6. **It holds no word**, neither what was written nor what it replaced.
   It is not sealed and is not in `sealedTables`. What a reader of the
   database alone learns beside ADR-0467 decision 6 is, of each change:
   - who made it, and whether a person, a bot, an errand or garam did;
   - when;
   - which parts it touched, by the names of decision 1, so that a text
     or a due time was changed, a question asked and one answered.

   They learn no title, text, due time or link by it, and not to whom a
   move gave the task or what it did. ADR-0467 decision 6 already gives
   who moved, asked and answered, and when.
7. **Who may read a task may read its rows, and nobody else.** The
   question is garam's ADR-0475 decision 5, for that one task. No role
   gives more: an administrator who is not in the task is answered as
   for one that is not there, and the rows are not in the organization's
   audit log.

   **The first version has no way to read them.** No operation, screen
   or tool answers them, and an errand is served none. The table is
   written, and garam's own code reads it for decision 4. An operation
   that shows them comes with whatever needs it.
8. **A task moved out of a page begins with one row**: `made`, `via`
   `garam`, no writer, at the time of the move. Who wrote the page's
   words is not carried over, and no writer means that it is not known.
   Whatever asks for a right of everybody who wrote a task takes a
   `made` with no writer for one who does not have it.
9. **A writer who is gone keeps their row.** A person's GRN stays as it
   does on a move, names nobody by then and is given to nobody again
   ([users.md](../users.md) §Erasing it). The column is in the list of
   `tests/integration/account_columns_test.go` as theirs is.

## Rejected alternatives

- **One row for each writer with the last version they wrote**, as
  `cowork_task_editors` was to be. It answers who wrote after a version
  and not when each did, which garam's ADR-0475 asks for.
- **The words that were replaced beside each row.** garam's ADR-0475
  decision 3 keeps no earlier wording.
- **Sealing the rows.** Who and when are in plaintext on moves already.
  Sealed, each row of a task would be opened to answer decision 4.
- **Columns on `task_moves`.** A change of the text is no move, and a
  list of moves would have to leave them out.
- **Adding the table when a rule needs it.** Every task made before it
  would have no known writer.
- **The version last confirmed and by whom, and whether words began
  outside, in the same step.** Both can be added later with nothing
  lost: an empty value then says "not confirmed" and "not known".

## Consequences

- Whoever reads the database learns how often and when each person and
  bot works on which task, more closely than by its moves.
- Rows made one say when the last of them was written and not the
  earlier ones.
- An organization's storage counts them with the task's other rows.
- Every task moved out of a page has no known writer, and a rule that
  asks who wrote it holds it until somebody confirms it.

## Signs the decision was wrong

- A write raises a task's version and leaves no row.
- Tasks gather more rows than words, which would say that rows of one
  writer are not made one.
- A rule about who wrote a task reads another table beside this one.
