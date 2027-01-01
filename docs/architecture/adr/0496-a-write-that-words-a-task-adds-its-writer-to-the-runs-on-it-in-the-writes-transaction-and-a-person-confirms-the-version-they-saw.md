# ADR 0496: A write that words a task adds its writer to the runs on it in the write's transaction, and a person confirms the version they saw

> Status: accepted, built in part; amends
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (decisions 1 and 7: what is kept of who asked and of a confirmation)
> Date: 2027-01-01

## Context

ADR-0475 decision 1 has a write of a task's title, text, due time, links
or answers, and a move that gives it, add its writer to every run in hand
on that task. Decision 7 reads who asked for given work from the writers
since the version last confirmed, and has `confirmTask` confirm one. A
run is not yet started for a task: the rule that starts one is decision
12's. What a task and a run keep for it is needed first, since a write
made before it is kept cannot be attributed afterwards.

## Decision

1. **A run says the task it is on**, in `bot_runs.task_id`. A run that is
   answered another task's words goes on with the task, the askers, the
   mark and the account of a person's turn of the run before it.
2. **Who a write is made for** is its writer. A bot's write is also for
   its owner and for who asked in the run it names, where that run is one
   of that bot's. A write under an errand is for the errand's owner and
   bot.
3. **Where that is not known, nobody is added and the runs on the task
   end**: a bot that names no run, a run that is not its own, or one
   nobody is known to have asked in.
4. **One who may not start the run's bot is added all the same**, and the
   run is told to stop. It stands 30 seconds, and each request of it in
   that time asks them too. A person is asked for `iam:bot.chat` on the
   bot and a bot for `iam:message.send`.
5. **A change row keeps who the write was made for** in `asked_for`,
   where that is more than its writer. Two writes become one row only
   where it is the same.
6. **A task keeps who confirmed it and the version**, the latest alone.
   Confirming a version that the same person confirmed is answered with
   the task as it is.
7. **A confirmation asks whether its person may chat with the bot that
   has the task**, and asks nothing where a person, an empty seat or
   nobody has it.
8. **A bot and a delegated token confirm nothing.**
9. **A company's file has each task as it is read**, which says nothing
   of a confirmation. Erasing an account keeps who confirmed and who
   asked, as it keeps who wrote.

10. **Who reopens the task, or asks in it, writes to it**, and is added
    as one who words it (garam ADR-0481 decision 8).
11. **A run cut off that may be gone on from is on its task too**: a
    write adds to it and stops it as it does an open one. The going on
    locks the task before it reads who asked, and is refused where they
    come to more than 20.

## Rejected alternatives

- **Add the writers when a run is next asked about**, from the change
  rows. Every request of a run would read the history of its task, and a
  write and the request after it could pass one another.
- **End a run at once where one added may not start its bot.** What it
  holds would be lost mid-write, where decision 1 has it told to stop.
- **Keep every confirmation.** Who asked is read since the latest.

## Consequences

- A write that words a task asks the policy service once for each run on
  the task, about every writer added to it, while the write's transaction
  is open.
- Two runs that each write the other's task at once, where both are to be
  stopped, can each wait for the other's row. The database ends one, whose
  write fails and may be sent again: no right widens. Locking every run in
  one order before a write's own run is read is not done for this.
- Decision 7's refusal where the bot has outside words to take comes with
  the restricted runs, which are not built.
