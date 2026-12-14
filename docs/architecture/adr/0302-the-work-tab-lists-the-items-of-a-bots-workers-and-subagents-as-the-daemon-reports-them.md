# ADR 0302: The Work tab lists the items of a bot's workers and subagents, as the daemon reports them

> Status: accepted
> Date: 2026-12-14

Drafted for #2832. It amends ADR-0265 decision 4.

## Context

- ADR-0265 decision 4 gave a bot's Work tab In progress, Up next and
  Done, and left out the items of the bot's workers and subagents,
  because the daemon reported one task in hand and no subagent of it.
- garam-bot ADR 0088 has the bot's host report each worker or subagent
  its task's harness runs as an item of the task, and interface 12
  release 0.19.0 answers them in the bot's `activity.items`: each with
  an `id`, a `summary` naming the subagent's kind, a `state`
  (`running`, then `done`, `failed` or `cancelled`), its start, its end
  and the tools it called.
- The core already copies a bot's activity to the page with every list
  and watch of the place (`internal/place`'s `Bot.Activity`).

## Decision

1. **The core copies the items with the activity.** `place.activityOf`
   copies them as the daemon answers them, reading a state it does not
   know as `unknown` as it reads an outcome (VER-5). A daemon before
   0.19.0 answers none, which is no item, and the page asks nothing
   more of it.
2. **In progress lists every running item beside the task in hand,**
   each a row of its own under the task, which unfolds the tools it
   called, oldest first, worded as the task's tool steps are ("Used
   {tool}"). An item can be quoted into the chat as the task can.
3. **Done lists the items that ended with the finished tasks,** in one
   list, newest first by when each ended, a failed item saying
   "Failed" in words as a failed task does.
4. **No word is added.** An item's summary is the daemon's display
   text, shown as it is; the rest of the rows use the words the Work
   tab already has.

## Consequences

- A bot whose harness starts a subagent shows it in In progress while
  it runs and in Done after, beside its task.
- A bot on a harness whose adapter names no subagent, or on a daemon
  before 0.19.0, shows the Work tab as before.
- An item is named in the daemon's words ("Subagent Explore"), in
  English in a Korean page, as a task's summary is.

## Signs the decision was wrong

- People cannot tell a task's subagents apart in the list, or want each
  one's steps in Done too.
- The items of a busy task push the task in hand out of the panel's
  view.
