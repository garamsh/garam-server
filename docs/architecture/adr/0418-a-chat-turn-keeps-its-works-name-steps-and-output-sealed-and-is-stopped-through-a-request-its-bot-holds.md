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

11. **The names a PC's bots gave their works are kept apart from
    presence**, for their owner alone (garam ADR-0417 decision 10).
    - The PC sends them by a route of the person's own session, for the
      bots that session may report with `reportMyRunner`, at most once
      in 2 seconds and only as a name comes, changes or ends. An entry
      is the bot, a random identifier the PC made, the name, the state
      and the two times. It has no member for a message, a step or an
      output, an unknown member is refused, and so is a name of more
      than 60 characters or more than one line. The refusal quotes no
      part of the name. `reportMyRunner` itself is unchanged.
    - The name is sealed under the owner's own space key, with an
      information string of its own, bound to the owner, the bot and the
      row. Where the key cannot be had the row is not written.
    - One route answers them, to the session of the person who owns
      them. It takes no organization and asks no policy, so no grant
      opens it, and a bot's token and a delegated one are refused.
      Asking for another person's bot answers as for one that does not
      exist. The rows carry no organization, and no list, stream, audit
      record, log or trace reads them.
    - A row is answered and kept while its work runs and for one hour
      after it ended, and for one hour after its PC was last heard. A
      running work whose PC has been silent for 90 seconds is not
      answered until the PC is heard again. The read holds to the hour
      by itself, and a sweep each minute deletes what is past it.
    - Deleting a personal bot or a registration deletes its rows in the
      same transaction, and deleting the person deletes theirs. The PC
      takes back the rows of a chat it deletes, and signing the PC out
      deletes all it sent.
    - The tests of the change put one marked name in and look for it in
      the answers and errors of every route a teammate, an admin of the
      organization and a bot may call that tells of the bot, in the
      stream, the log, the traces and the audit records, and in the
      stored row's bytes. A test stops the clock past the hour, and one
      deletes the bot.

## Consequences

- A bot at work costs one held request and a report for each start and
  end; a watched one costs a report every 2 seconds beside. A thousand
  bots at work with nobody watching hold a thousand requests over the
  replicas and send no output.
- garam holds what a command printed for 7 days, at most 256 KiB for
  each turn. A database backup holds it, sealed, as long as it is kept.
- An organization whose key service is out of reach sees works without
  words until it is back; what was dropped meanwhile stays dropped.
- The key's rotation reads three more tables, one of them under the
  keys of persons.
- garam-server opens a name to answer its owner, so its seal protects
  the database and its backups and not against who holds the root key. A
  backup holds a name, sealed, past its hour.

## Signs the decision was wrong

- Held requests, and not turns, are what a replica runs out of.
- Rows of steps under an old key version that keep it from being
  removed.
- A stop answered and a bot that still works a minute later.
- Most kept output is never opened.
- A row of a PC's name older than an hour after its end, or one of a bot
  that is gone.
