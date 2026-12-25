# ADR 0419: The server gives a reply the message it quotes, and gives a cluster bot the quote with its turn

> Status: accepted
> Date: 2026-12-25

The server's side of garam ADR-0418.

## Context

A person replies to one message of a chat by naming it (`repliedTo`).
A chat is read a page at a time, so the message named may be on another
page than the reply, and a cluster bot's turn carried the reply's words
alone.

## Decision

1. **Both are read with a join, and nothing is stored or migrated.**
   The page of messages gives each reply the message it names
   (`ChatMessage.quoted`): its sender, its first 200 characters, and
   whether the reply has that sender and the same whole body. Where it
   has, the message it says again is followed, through every earlier
   time it was said, to the message it quotes, which the page gives
   beside it (`ChatMessage.quoted.quoted`).
2. **A claimed turn carries the whole quoted message**
   (`BotChatTurn.quoted`); where the reply says one again, what that
   one quoted.
3. **The web decides "sent again" by the server's word** (`again`),
   not by `repliedTo` alone: a reply that quotes leaves the earlier
   message's missing answer marked.

## Consequences

- A page of messages reads each quoted message by its primary key, and
  walks back from each one said again with one more query.
- A screen reads `quoted` from a server that serves it, so the server is
  deployed before the screens.
- The latest message of a conversation in the list carries no quote.

## Signs the decision was wrong

- A list of conversations that has to draw a quote.
