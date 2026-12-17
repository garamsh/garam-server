# ADR 0230: A bot has a default conversation and topic conversations that each keep their own messages and hand-off, while SOUL and memory stay the bot's

> Status: superseded by ADR-0265
> Date: 2026-12-12

Drafted for #2487, which reserves no number: 0230 is the next free one
on `dev` and in the open pull requests, which hold none after 0229.

## Context

- **What is built.** The hub keeps one chat between the owner and each
  bot, which a bot's task input names only by who sent it. A bot keeps a
  hand-off of that chat in `/workspace/handoff/` (ADR 0226), and the
  daemon gives a bot one task at a time and holds no conversation of its
  own.
- **What the first release asks** (#2460, #2487, #2324). The Chat screen
  shows a default conversation for each bot and topic conversations
  under it, the engine-independent hand-off file and several chats for
  one bot.

## Decision

1. **A conversation is a thread of the owner's chat with one bot.** Each
   chat message is in one thread: `default`, which every bot has and
   which has no record, or a topic thread the owner opened, which has an
   identifier, a title of 1 to 80 characters, its bot and whether it is
   closed. Messages kept before are in `default`. Only a chat between the
   owner and a bot is in a topic thread; mail and any other chat are in
   `default`.
2. **The owner opens, lists, retitles and closes topics.** `CreateThread`,
   `Threads`, `RenameThread` and `CloseThread` of `message.Service`,
   bound as the same names of `MessageService`, with `SendMessageIn` and
   `ConversationIn` to send to and read a thread. The default is neither
   retitled nor closed. A closed thread takes no new message from the
   owner or the bot, is not listed, and stays readable; a task already
   given to the bot still ends and its answer is kept in the thread.
3. **A task carries its thread.** A chat to a bot in a topic thread
   gives a task whose input opens with the conversation's title and
   identifier, the path of its hand-off, `/workspace/handoff/owner--<id>.md`,
   and the thread's own earlier messages, the last 20 at most, each
   clipped to 500 characters and the oldest dropped until the input
   fits what the daemon reads. It holds no other thread's message. The
   `default` thread's input stays as it was. SOUL, the memory note and
   the memory files are the bot's, so every thread shares them; the
   hand-off is the thread's.
4. **The bot's `send_chat` names the conversation it answers.** It takes
   an optional `conversation`: a topic's identifier or `default`. Left
   out, a chat to the owner goes to its task's thread. A thread that is
   none, another bot's or closed is refused with the reason, and so is
   one on mail.
5. **A task's answer is in its task's thread.** The hub keeps the
   answer it takes from the daemon in the thread of the message that
   gave the task.
6. **The memory note names the hand-off by the task.** A new bot's note
   says the hand-off is named after who it talks with, or as a task says
   for a topic conversation. A bot declared before keeps its note, and
   the path in the task input is what it follows.

## Alternatives rejected

- **A daemon session for each thread.** The daemon holds none, and the
  hand-off already carries a conversation across engines.
- **Every earlier message in the input.** It would grow with a thread
  past what the daemon reads; the hand-off holds what the 20 leave out.
- **A row for the default thread.** It would need a row for each bot
  made, and a backfill of the bots kept before.

## What it supersedes

Nothing. It adds threads to the chat of ADR 0219 decisions 9 to 11.

## Consequences

- One bot still works one task at a time, so threads take turns.
- A bot declared before this keeps its memory note, which tells it less
  about topic hand-offs than the input does.
- A closed thread cannot be reopened.

## Signs the decision was wrong

- Bots mix a topic's context with another's although the input holds
  none of it.
- Owners need to reopen or delete topics.
- The 20 earlier messages are too few or too many to carry a thread.
