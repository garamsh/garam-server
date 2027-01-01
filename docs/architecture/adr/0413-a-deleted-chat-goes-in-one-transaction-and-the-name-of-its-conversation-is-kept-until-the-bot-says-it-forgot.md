# ADR 0413: A deleted chat goes in one transaction, and the name of its conversation is kept until the bot says it forgot

> Status: accepted, superseded in part by
> [ADR-0418](./0418-a-chat-turn-keeps-its-works-name-steps-and-output-sealed-and-is-stopped-through-a-request-its-bot-holds.md)
> (a turn being answered is not stopped); amended by
> [ADR-0478](./0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
> (a registered bot is told to forget the conversation of a call from
> Slack)
> Date: 2026-12-23

The server's side of garam ADR-0413.

## Context

A person names, archives and deletes their chats. An organization's chat
is kept here as messages, read marks, chat turns and the
conversation's name (`bot_chat_contexts`); what the engine recorded under
that name is in the bot's workspace, which this server cannot reach. A
reply, a claim and a post may run while a person deletes.

## Decision

1. **A name and an archiving are a row of `org_chat_settings`, one for
   each person and conversation.** A message a person or bot writes
   removes the archiving of both sides; a notice does not.
2. **A deletion is one transaction** that takes the chat's turns, then
   the organization's chat, in the order a reply takes them. It deletes
   the messages, marks and settings, and moves the conversation's name
   to `bot_chat_forgets`. A claim in flight on a turn is waited for
   before the name is moved, so no turn is given a name that outlives
   the chat.
3. **The bot's process reads the names to forget by a route of its own
   and acknowledges each** (`listBotChatForgets`,
   `ackBotChatForget`). A name of a bot that is placed nowhere is
   dropped by the sweep of orphaned turns.
4. **A chat of a bot that is gone is listed by the name its declaration
   had, marked gone**, and is deleted as any other.
5. **A chat between two members is not deleted**: its words are the
   other's too.

## Consequences

- This server holds no word of a deleted chat, only a random name until
  the bot says the records are gone.
- A turn a bot is answering is not stopped; its answer is refused.
- A delete and a reply to a turn posted during it can deadlock;
  PostgreSQL aborts one, and nothing of it is kept. A deletion that was
  stopped is made again, three times in all.
- A turn's reply and a message's answer to another are indexed, so
  deleting a message does not read either table whole.
- A bot registered from a person's own computer is never told: what that
  computer recorded of the chat stays, and the console says so.
- A bot whose process predates the routes keeps its records until it is
  replaced.

## Signs the decision was wrong

- Rows of `bot_chat_forgets` that stay while their bot polls.
- A deleted conversation whose records are resumed by a later turn.
- Deadlocks logged between deletions and replies.
