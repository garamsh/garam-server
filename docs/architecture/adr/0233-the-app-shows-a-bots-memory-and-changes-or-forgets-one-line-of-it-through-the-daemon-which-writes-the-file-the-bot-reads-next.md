# ADR 0233: The app shows a bot's memory and changes or forgets one line of it through the daemon, which writes the file the bot reads next

> Status: accepted
> Date: 2026-12-12

Drafted for #2489. On `dev` the last number is 0232. Number 0233 was
taken for this ADR when #2567 was opened (2026-12-11, before #2579 and
#2580, which carry an ADR 0233 of their own on the canvas's images); the
open pull requests also hold 0234 to 0236. The PM settles which pull
request keeps 0233 before either merges.

## Context

The Bots page's Memory tab shows what a bot remembers and lets its owner
correct a line or have the bot forget it (#2460). ADR-0219 decision 6
and board #2343's D7 say the hub writes neither `MEMORY.md` nor
`memory/`: a bot's data volume is its own, a program in the user's
session cannot write it (garam-bot ADR 0059), and the hub reads the
memory only once interface 12 serves it. That decision left open who
changes a line.

garam-bot ADR 0065 closes the gap on the daemon's side: interface 12
release 0.7.0 serves a bot's `MEMORY.md` and the files of `memory/` to
the place owner, and changes or drops one line of either, writing the
file in the bot's home through interface 3.

Three owners of a change were weighed: a tool the bot calls to edit its
own memory, which the owner's page cannot call and which asks a model to
carry out the owner's correction; the hub writing the volume, which the
bot's ownership of it refuses; and the daemon writing on the owner's
request.

## Decision

1. **The daemon changes the memory, and the hub asks it to.** The hub
   writes nothing in a bot's home. `internal/place/` gets `Memory`,
   `EditMemory` and `ForgetMemory`, which call interface 12's memory
   routes and require release 0.7.0. D7 and ADR-0219 decision 6 stand:
   the hub still does not write `MEMORY.md` or `memory/`, and this ADR
   is the reading and the asking they said would follow.
2. **A line is named by its number and what the owner read there.** The
   page sends the line's number and its text, and the daemon refuses
   with `memory_changed` where the file no longer holds that text at
   that number. The hub answers it as a state the page acts on, and the
   page reads the file again.
3. **The hub shows lines and files, not a parsed memory.** The index
   `MEMORY.md` is one line for each memory; the hub numbers its lines
   from the file, skips blank ones, and lists the files of `memory/` its
   lines point at as `(memory/<name>.md)`. The bot writes the index,
   so a line that points at no file is still a line. Topic files are
   read the same way.
4. **A change reaches the bot's next task.** The adapter gives the
   harness `MEMORY.md` at each conversation's start (garam-bot ADR 0059
   decision 5) and each task starts a conversation, so the line the
   daemon wrote is the one the next task starts from. A task already
   running keeps what it read. The hub adds no step of its own.
5. **What the daemon cannot read is a state, not an empty memory.** A
   bot with no workspace the daemon serves, or none made yet, is
   `noHome`; a stopped one is `stopped`; a daemon before release 0.7.0
   is `daemonOlder`; another account is `forbidden`. A `MEMORY.md` the
   bot has not written reads as no lines. Nothing writes a bot's memory
   until the adapter's home is built (garam-bot ADR 0059, #2557), so
   every bot's memory is empty, or `noHome`, until then; the hub keeps
   no memory of its own to fill the gap.
6. **The owner's page forgets a line by dropping it.** `forget` removes
   the line and keeps the others. It does not ask the bot to unlearn
   anything it has already put in a conversation.

This amends ADR-0219 decision 6 in part: the hub now reads and asks for
changes through interface 12, as the decision foresaw, and still writes
nothing in the bot's volume.

## Consequences

- The Memory tab works against a daemon of release 0.7.0 that links a
  workspace provider and a bot whose home holds a memory, and shows its
  honest state in the other cases.
- A write of the bot's own that overlaps the daemon's change is lost
  (garam-bot ADR 0065); the memory has no history to undo it from.
- The app serves the owner's account alone: the daemon refuses another
  uid (`memory_forbidden`), and the hub shows `forbidden`.

## Signs the decision was wrong

Owners edit memory while bots run, and lost writes are noticed; then the
change moves into the adapter, at a task's start, and the hub asks the
daemon to queue it.
