# ADR 0418: A chat turn keeps its work's name, steps and output sealed, and is stopped through a request its bot holds

> Status: accepted, not built; supersedes in part
> [ADR-0413](./0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md)
> (a turn being answered is not stopped)
> Date: 2026-12-24

The server's side of garam ADR-0417. The bot's process is bot
ADR-0117's.

## Context

A cluster bot's process tells garam `online` or `working` and nothing
of what it does. garam ADR-0417 shows the person of a conversation the
work's name, its steps and their output, and lets them stop it. What a
shell prints can hold anything, and with a thousand bots at work a
report of every step to every viewer is load nobody reads.

## Decision

1. **A turn has one work.** It is a row beside `bot_chat_turns` with the
   name, the times and state, how many are done of how many, and when
   the engine last said anything; each step is a row under it with its
   words, state and times, and its output. They go with the turn, so the
   deletion of a chat removes them in its one transaction. Only the
   process that holds the turn's claim writes them, and a turn handed
   out again begins its work anew.
2. **Every word of them is sealed** under the organization's space key,
   the one Cowork's pages use (ADR-0356, ADR-0379).
   - The key of each conversation is derived with an information string
     of its own, so no page's key opens a step and no step opens as a
     page. A value is bound to the organization, the conversation, the
     column, the row and the key's version.
   - Where the key cannot be had, the words are dropped, the state and
     times are kept, and the turn goes on. Nothing is written open, and
     no word is logged.
   - A new version of the key seals these rows again too, and an old
     version is removed only once none of them is under it.
3. **The process reports a turn's work in batches** through
   `api/machine.yaml`, with the token and proof of its chat polls: a
   step as it starts and ends, and output while the turn is watched.
   garam takes at most 32 KiB for a step, 256 KiB and 200 steps for a
   work, and refuses more. The process has taken secrets out before
   (bot ADR-0117 decision 4), and garam checks sizes and no words.
4. **The process holds one request for the turn it runs,** answered as
   soon as the turn becomes watched or unwatched or is to be stopped,
   and after 25 seconds otherwise. `pg_notify` wakes the replica that
   holds it. A bot with no turn in hand holds none, and these requests
   are counted apart from the two polls.
5. **The person reads an opened conversation as a stream**, begun with
   the work whole and then sent what changed, gathered for 2 seconds. An
   open stream is what makes the turn watched, for 15 seconds after it
   was last heard of. It asks `iam:chat.read` as it opens and each
   minute, and answers another member, an admin among them, as a
   conversation that is not there.
6. **`listChats` answers each conversation's works** to its person: the
   name, state and times of the one in hand, those that wait and those
   ended within the hour, and no step. `streamPresence` gains one event
   that says to the person alone which conversation's work changed, at
   most once in 2 seconds and with no word of it. The presence of a bot
   is unchanged for everyone.
7. **The person stops a turn of their own.** A turn that waits is
   completed and never handed out. One in hand is marked, its process
   told by decision 4, and what the bot had said is kept as the answer.
   A stopped turn is given no notice that it went unanswered. The right
   to chat with the bot is not asked, so one who lost it can still stop.
   A process that does not answer within its claim's lease leaves the
   turn ended as stopped all the same.
8. **Deleting a chat stops its turns first**, by the same mark. The
   process is told that the turn is gone and stops its task, then
   forgets the conversation as ADR-0413 has it.
9. **Output is removed after 7 days** by the hourly sweep. The name, the
   steps and their times stay as long as the turn.
10. **A process or a client of before is served as it was.** A turn with
    no report has no work, and every new member is optional.

The report of a person's own PC (`reportMyRunner`) may later carry the
name of a work, sealed and answered to the bot's owner alone. garam
takes and keeps none now.

## Consequences

- A bot at work costs one held request and a report for each start and
  end; a watched one costs a report every 2 seconds beside. A thousand
  bots at work with nobody watching hold a thousand requests over the
  replicas and send no output.
- garam holds what a command printed for 7 days, at most 256 KiB for
  each turn. A database backup holds it, sealed, as long as it is kept.
- An organization whose key service is out of reach sees works without
  words until it is back; what was dropped meanwhile stays dropped.
- The key's rotation reads two more tables.

## Signs the decision was wrong

- Held requests, and not turns, are what a replica runs out of.
- Rows of steps under an old key version that keep it from being
  removed.
- A stop answered and a bot that still works a minute later.
- Most kept output is never opened.
