# ADR 0418: A chat turn keeps its work's name, steps and output sealed, and is stopped through a request its bot holds

> Status: accepted, built; supersedes in part
> [ADR-0413](./0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md)
> (a turn being answered is not stopped); superseded in part by
> [ADR-0472](./0472-the-server-takes-and-answers-no-name-of-a-pc-bots-work.md)
> (decision 11)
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
   deletion of a chat removes them in its one transaction. A report
   names the `claim_id` the turn was handed out under and is kept while
   that is the turn's, its lease run out or not: a task outlasts the 30
   seconds of a lease. A turn handed out again has another, and begins
   its work anew.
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
     version is removed only once none of them is under it. The tables,
     and that of decision 11, are among those the resealing knows, as
     rows that stay: the way back to unsealed pages leaves them sealed.
3. **The process reports a turn's work in batches** through
   `api/machine.yaml`, with the token and proof of its chat polls: a
   step as it starts and ends, and output while the turn is watched,
   gathered for 2 seconds.
   - garam keeps the sizes of bot ADR-0117 decision 5 by the same rule
     and refuses no report for them: 32 KiB for a step's output, 256 KiB
     and 200 steps for a work, the oldest ended going first, and the
     lengths of a label, a subject and a command. The work keeps the
     number of all its steps.
   - Reports have a bound of their own, 60 a minute for a bot, apart
     from the polls and the reply, so none takes the place of an answer.
   - The process has taken secrets and what connectors answered out
     before (bot ADR-0117 decisions 4 and 10). garam checks sizes and no
     words.
4. **The process holds one request for the turn it runs,** answered as
   soon as the turn becomes watched or unwatched or is to be stopped,
   and after 25 seconds otherwise. `pg_notify` wakes the replica that
   holds it. A bot with no turn in hand holds none, and these requests
   are counted apart from the two polls and from the reports.
5. **The person reads an opened conversation as a stream**, begun with
   the work whole and then sent what changed, gathered for 2 seconds. An
   open stream is what makes the turn watched, for 15 seconds after it
   was last heard of. Every read of a step or an output, the stream and
   any other, asks `iam:chat.read` and `iam:bot.chat` on the bot. The
   stream asks both again each minute, and whether the session still
   holds, and ends where one does not. A person holds as many of these
   streams as of `streamPresence`: 8 in an organization and 64 of all.
   Another member, an admin among them, is answered as for a
   conversation that is not there.
6. **`listChats` and `listMyChats` answer each conversation's works** to
   its person: the name, state and times of the one in hand, those that
   wait, which have no name, and those ended within the hour. They hold
   no step and count no subagent. A screen reads them again every 15
   seconds while it shows them. `streamPresence` is unchanged.
7. **The person stops a turn of their own.** A turn that waits is
   completed. One in hand is marked and its process told by decision 4.
   A stopped turn is never handed out again, whatever its lease.
   - The process has 30 seconds from the stop, not from its lease, which
     has mostly run out by then, to send the last report and what the
     bot had said, under the turn's `claim_id`. garam takes neither
     after that. The hand-out and the reply gain `claim_id` as an
     optional member, and a reply without it is taken by its turn alone,
     as today.
   - The sweep that ends orphaned turns, every 30 seconds in `serve
     machine`, completes a stopped turn whose 30 seconds are past, so it
     ends where no process is left. Until the sweep comes, every read
     answers such a turn as stopped, and no claim takes it.
   - A stopped turn is given no notice that it went unanswered. The work
     says that it was stopped.
   - The right to chat with the bot is not asked, so one who lost it can
     still stop.
8. **Deleting a chat stops its turns first**, by the same mark. The
   request the process holds then answers that the turn is gone, as does
   any report of it. The process stops its task and forgets the
   conversation as ADR-0413 has it.
9. **Output is removed after 7 days** by the hourly sweep. The name, the
   steps and their times stay as long as the turn.
10. **A process or a client of before is served as it was.** A turn with
    no report has no work, and every new member is optional.

11. **The names a PC's bots gave their works are kept apart from
    presence**, for their owner alone (garam ADR-0417 decision 10).
    - The PC sends them by a route of the person's own session, at most
      once in 2 seconds and only as a name comes, changes or ends. The
      person must own the bot: its personal record is theirs, or its
      registration names them as its owner. `iam:bot.pc-host` alone is
      not enough. A bot that changes its owner loses its rows.
    - An entry is the bot, a random identifier the PC made, the name,
      the state, and how long ago the work began and ended. It has no
      member for a message, a step or an output. The route reads its
      body strictly, unlike the API's other routes, which pass over a
      member they do not know: such a member is refused, and so is a
      name of more than 60 characters or of more than one line. The
      refusal quotes no part of the name or the member.
    - Changes are counted by a `revision` as `reportMyRunner` counts its
      own, and `all` replaces what garam holds of the PC. The PC sends
      `all` as it starts, as it signs in and after a report that failed
      or was answered with another revision. A row that is not in it is
      deleted, so an end or a deletion that was lost, or a chat deleted
      while garam was out of reach, leaves nothing. A PC has 200 rows at
      most: past that its oldest ended go. `reportMyRunner` itself is
      unchanged.
    - The name is sealed under the owner's own space key, with an
      information string of its own, bound to the owner, the bot and the
      row. Where the key cannot be had the row is not written.
    - One route answers them, to the session of the person who owns
      them. It takes no organization and asks no policy, so no grant
      opens it, and a bot's token and a delegated one are refused.
      Asking for another person's bot answers as for one that does not
      exist. The answer has garam's present time beside the times of the
      rows, so that a screen whose clock is wrong counts right. It is
      read again every 15 seconds while it is shown. The rows carry no
      organization, and no list, stream, audit record, log or trace
      reads them.
    - A row is answered and kept while its work runs and for one hour
      after it ended, and for one hour after its PC was last heard. The
      hour begins when garam first took the end, by garam's clock, and a
      later report does not begin it anew. The end of a work garam holds
      no row of is not kept, so `all` brings back nothing that went. A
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
      stored row's bytes. Others pass the hour, delete the bot, lose
      an end and a taking back and then send `all`, delete a chat while
      garam is out of reach, and report as a holder of `iam:bot.pc-host`
      who is not the owner.
    - A PC answered 404 by a garam of before asks again after an hour.

## Consequences

- A bot at work costs one held request and at most a report every 2
  seconds, with output only while it is watched. A thousand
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
- Answers of a bot refused for its rate while it reports.
- Rows of steps under an old key version that keep it from being
  removed.
- A stop answered and a bot that still works a minute later.
- Most kept output is never opened.
- A row of a PC's name older than an hour after its end, or one of a bot
  that is gone.
