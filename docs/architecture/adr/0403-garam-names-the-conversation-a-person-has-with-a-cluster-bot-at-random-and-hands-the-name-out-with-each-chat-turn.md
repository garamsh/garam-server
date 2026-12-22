# ADR-0403: garam names the conversation a person has with a cluster bot at random and hands the name out with each chat turn

- Status: accepted
- Date: 2026-12-23

## Context

A cluster bot forgot what a person had said a turn before
(garamsh/garam#3400): each chat turn was a conversation of its own. The
bot's process can continue one (garam bot ADR 0110), and needs to be
told which. A bot chats with several people, so who names it decides
whether one person's words reach another's conversation.

## Decision

1. **garam keeps one name for one person and one bot**
   (`bot_chat_contexts`), a random uuid drawn as their first turn is
   handed out. It is read from the turn's own row and sender, in the
   transaction that claims the turn, and from nothing they wrote.
2. **`pollBotChat` hands it out as the turn's `contextId`**, with
   `continued`, whether the bot itself answered a turn of theirs before,
   so a process that holds nothing of the conversation can say so.
   garam's own notices are not the bot's answers. A process of an
   earlier release ignores both.
3. **No route shows the name to a person**, and it admits nobody to
   anything.
4. **Deleting a chat deletes its row**, so the next turn is given another
   name. garam deletes no chat yet; the change that adds it deletes the
   row and tells the bot's process which conversation to forget.
5. **Only a person's one-to-one chat has turns** (ADR-0360), so only it
   has a name.

## Rejected alternatives

- **The person's GRN as the name.** The bot is told it, and a deleted
  chat would be named the same again.
- **A code derived from the GRNs under a key.** It needs a key to keep,
  and a deleted chat still keeps its name.

## Consequences

- The names of the conversations begun before this are drawn at their
  next turn, which `continued` marks as one the bot answered before, so
  the person is told once that the bot does not remember it.
