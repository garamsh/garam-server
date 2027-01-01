# ADR 0360: A message a person posts to a cluster bot is a chat turn its process polls apart from its mailbox, and its answer returns to the conversation

> Status: accepted; supersedes ADR-0303 decision 6; amended by
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (`pollBotChat` hands out given work and an automation too; not built)
> and [ADR-0486](./0486-a-bots-answer-ends-its-chat-turn.md) (decision 3:
> the answer acknowledges the turn), and by
> [ADR-0491](./0491-a-message-or-a-chat-turn-wakes-its-bots-held-poll-as-it-is-stored-and-the-poll-reads-again-every-five-seconds-besides.md)
> (a stored turn wakes the poll)
> Date: 2026-12-21

Decided by Theo on 2026-12-21, Cupa's confirmation pending. Drafted for
the first release's blocker that a bot an organization placed on a
cluster answers no chat: a person's message to `e2e-pong`
(`grn:dba211d253d0b848/iam/bot/decl-4ddeb1ce753a8690`) was kept in the
conversation while the bot's runtime, its session open, polled its
mailbox every 30 seconds and was answered 204 each time.

## Context

- **What ADR-0303 left open.** A person chats with a bot the
  organization placed on a cluster where `iam:bot.chat` on it allows
  them, and the message is kept with the conversation; decision 6 left
  how the bot's process reads and answers it to #2534's follow-up.
  `Store.Post` (`platform/internal/chat/postgres/postgres.go`) wrote the
  chat's table alone, so nothing reached the bot.
- **The mailbox is not that path.** A bot's mailbox
  (`pollBotMailbox`, ADR-0194) is the `messages` queue bots post to
  each other through, and the runtime gives every hand-out of it as
  material quoted after a fixed task, never as an instruction
  (garam-bot ADR 0102, under ADR-0321 decision 5 and the owner's
  2026-12-15 decision on garamsh/garam#2465). Chat and messages are two
  paths: a chat is a person instructing a bot, a message is mail one
  bot reads (Cupa's condition of 2026-12-21). A person's chat put into
  the mailbox would either reach the bot as material it is told not to
  act on, or, given as an instruction, undo the 2026-12-20 fix that
  stopped a message running as a command.
- **The desktop's path.** A bot on a person's PC takes its owner's chat
  as an instruction: the daemon writes it into the bot's inbox
  (garam-bot ADR 0102 decision 2), and the task's answer is read back
  from its record. A cluster bot has no daemon, and its only path to
  garam is its controller binding, polled with its own bot token
  (ADR-0191 decision 6).

## Decision

1. **A message a person posts to a bot placed on a cluster is one chat
   turn of that bot**, written in the transaction that keeps the chat
   message (`bot_chat_turns`, migration 000168), so a kept message is a
   turn and a refused one is none. The post's checks are ADR-0303's
   unchanged: the person is a participant, and `iam:bot.chat` on the
   bot allows them. A turn names the chat message, whose sender and
   body it is handed out with.
2. **The turns are a queue of their own, never the mailbox's.** The
   `messages` table, `pollBotMailbox` and what the runtime makes of a
   mailbox hand-out do not change.
3. **The bot's process long-polls `pollBotChat`**
   (`POST /bots/{bot}/chat`) with the token and proof `pollBotMailbox`
   takes, for its own GRN alone. The poll is the mailbox's: the next
   poll's cursor acknowledges, a turn handed under the poll's key and
   not acknowledged is handed out again first, another key's waits out
   its 30-second lease, each hand-out spends one of three attempts, and
   a poll waits up to 30 seconds and answers 204. Each replica bounds a
   bot's chat as it bounds its mailbox, counted apart, since a process
   holds a poll of each at once.
4. **A turn is the person's instruction.** The runtime gives it as the
   task's input as written, from the person; it is not quoted after the
   fixed task a mailbox message is (garam-bot ADR 0105).
5. **The bot answers a turn with `replyBotChat`**
   (`POST /bots/{bot}/chat/turns/{turn}/reply`): the answer is the
   bot's message in the turn's conversation, to the person and replying
   to their message, so the person reads it in Chat. A turn keeps one
   answer, and a second reply answers the first. A turn the bot was
   never handed is 404.
6. **No loop.** An answer is kept by the reply alone, and a turn is
   written only for a message whose sender is a person, so a bot's
   words never become a turn of any bot.
7. **A turn is not signed.** It reaches the bot over the TLS of the
   machine origin its binding trusts, in answer to the bot's own token,
   and names who sent it as the chat recorded it. ADR-0101's signature
   vouches for a sender a bot cannot otherwise place, which a person
   `iam:bot.chat` admitted is not.

## Rejected alternatives

- **Post the chat into the bot's mailbox.** It mixes an instruction
  into the path whose every hand-out is material, so the runtime could
  not tell them apart without trusting a field a sending bot writes.
- **A kind on the `messages` row.** It keeps one queue, and every
  mailbox reader, status read and sweep would have to skip the chat's
  rows; the turns' claim columns are the only part they share.
- **Have the runtime read the chat with the browser API.** A cluster
  bot holds no registered bot's credential, and reading the chat would
  need a cursor of its own over every conversation.

## Consequences

- A person writes to a cluster bot in Chat and reads its answer there,
  as with a bot on their PC.
- garam's `api/machine.yaml` gains `pollBotChat` and `replyBotChat`,
  and the runtime polls them beside its mailbox; a runtime of before
  then polls only the mailbox, and its turns wait in the queue until a
  runtime that reads them polls.
- A turn's answer is what the task said; one that said nothing is
  answered with how it ended.

## Signs the decision was wrong

- Organizations want a cluster bot's chat in its mailbox after all, as
  mail the bot weighs rather than an instruction.
- A turn's sender needs vouching to a bot that does not trust its
  binding's origin.
