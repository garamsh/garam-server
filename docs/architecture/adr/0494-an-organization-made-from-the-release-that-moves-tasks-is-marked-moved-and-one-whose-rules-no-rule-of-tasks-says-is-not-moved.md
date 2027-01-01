# ADR 0494: An organization made from the release that moves tasks is marked moved, and one whose rules no rule of tasks says is not moved, and one that holds tasks of before is moved only where an operator turns it on

> Status: superseded by
> [ADR-0499](./0499-no-task-of-before-is-moved-and-every-organization-is-marked-moved.md); amends
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 9, which it replaces, and on which organizations the move of
> decisions 17 and 18 takes)
> Date: 2027-01-01

## Context

ADR-0467 decisions 17 and 18 move the tasks of each organization once,
and decision 21 has the old operations answer 410 from the mark of that
move on. An organization made after the release has nothing to move.
Left unmarked until the mover finds it, it would serve the old
operations for its first minute and could write a task in the old form,
which the move would then carry over.

ADR-0467 decision 9 has the move write, for a `forbid` on the actions of
documents, a twin of it on the actions of tasks. A rule that names
`document.read`, `document.write` or `document.errand` says nothing of a
task, which is no document, so a moved organization would lose what the
rule refused. Writing the twin means the platform writing a guardrail no
person wrote, through a path that does not exist.

## Decision

### Organizations that hold tasks of before

The move of an organization that holds anything of before is the
operator's to start, by one setting of the server (`GARAM_TASKS_MOVE`,
`api.moveTasks`), off by default. Off, an organization moves by itself
only where it holds none: no task, one in the trash too, no one a task
names, no move, no notice, no question, no errand, no page the index of
tasks has not looked at, and no task of a seat still to be moved. What it
holds is counted and the mark written in one transaction, under the lock
that holds off the writes of tasks. The trigger that freezes the old rows
takes the same lock, so the count also waits for a write of a server of a
version before, which takes none of its own. Any other organization is
left on the old operations, with no row of it changed, and
`garam tasks status` says it waits. A move that has begun is taken to its
end whatever the setting is. An old operation whose transaction finds the
tasks moved answers 410, though its request was let through before.

The notices of no organization, those of people's copies of pages, move
whatever the setting is.

The setting is turned on once every server runs a version that has it:
the move of what there is copies while the old rows still answer, and a
server of a version before does not know that a move has begun.

### Organizations whose rules name documents

No twin is written. Before an organization is marked, the move reads its
rules, drafts too. One that has a `forbid` naming one of those three
actions, or every document by its kind, on more than one page or folder,
or one that cannot be read for that, is not moved and keeps the old
operations. Where the policy service does not answer, nothing is moved
and it is asked again the next turn. A rule on one page or folder gets no
twin under decision 9 either and holds nothing back, and one of every
action and resource is a rule of tasks already.

`garam tasks status` names the organizations left and their rules, and
the log and a metric say so too. Once an owner has written the rules of
`task.*` themselves, an operator passes that organization by name with
`garam tasks pass`; there is no passing of all at once. `garam tasks
back` forgets the pass.

The making of an organization writes its mark in `task_moving`, with the
time it was moved, in the same statement that writes the organization.
Every organization made from that release on starts with its tasks
moved, and none is picked one by one. `garam tasks back` takes the mark
away as it takes every other.

### Rejected alternatives

- **Move every organization as the server starts.** An operator could not
  look at what a move would take before it began, and a fault of the move
  would reach every organization's tasks at once.
- **Write the twins.** It gives the platform a way to write an
  organization's guardrails, and an organization's move would wait on that
  path being built and reviewed. Leaving the organization as it is widens
  nothing and asks its owner, who knows what the rule was for.
- **Leave it to the mover.** A new organization would be half old for
  as long as the mover takes to come round.
- **Read the organization's making against the time of the release.**
  Two forms of one fact, and the time would have to be kept somewhere.

## Consequences

A new organization never has a row in the old task tables. The release
before this one, run again after `garam tasks back`, reads it as any
organization that is not moved. A test world that builds the old form
takes the mark away first. An organization left for its rules stays on
the old form until somebody acts, so the old tables cannot be dropped
while one is left.

## Signs the decision was wrong

A need to make an organization whose tasks are kept in the old form, or
many organizations left for their rules.
