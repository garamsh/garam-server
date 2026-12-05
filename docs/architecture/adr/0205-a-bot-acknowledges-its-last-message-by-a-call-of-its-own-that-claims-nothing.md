# ADR 0205: A bot acknowledges its last message by a call of its own that claims nothing

> Status: accepted
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2185, under the number the Garam PM reserved there.

## Context

[ADR-0194](./0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md)
acknowledges a message by the next poll naming its cursor, and every
such poll goes on to claim another. A bot told to stop after the
message in hand can only leave it unacknowledged, so it is handed out
again and its task runs twice.

A poll taking `limit=0` was the other shape. A poll holds one of the
bot's two slots, opens the signing key, releases what its process
holds, waits and claims; a limit of zero would skip each of those, and
give one operation two meanings and two sets of answers.

## Decision

1. **`ackBotMailbox`, `POST /bots/{bot}/mailbox/ack?cursor=`,
   completes the message the cursor names and does nothing else to the
   queue**, answering 204. It claims, releases and signs nothing.
2. **It is idempotent as the poll's acknowledgement is**: a cursor
   already acknowledged is answered 204, and one whose message was
   handed out again, or that names no hand-out of the bot, 409.
3. **It authenticates as `pollBotMailbox` does** (ADR-0194 decision 5),
   so a bot's token is accepted on these two routes.
4. **It counts against the bot's 300 polls a minute on a replica and
   takes neither of the two held slots**, so a poll still held does not
   refuse a stopping bot.
5. **The next poll's cursor still acknowledges.** ADR-0194 stands.

## Consequences

- A bot stops after a task without that message being handed out
  again, once its call is answered.
- A bot that dies before the call is answered 204 may be handed the
  message again, as a lost poll's is.
- garam-bot binds to `platform/api/machine.yaml` §ackBotMailbox.
- A running bot keeps one call per message.

## Signs the decision was wrong

- Bots call it after every message and then poll, two calls where one
  did.
- Messages acknowledged by a draining bot are still seen handed out
  again.
