# ADR 0423: A bot's suggestion of what to say next is held in memory alone, and given to the person of the chat

> Status: accepted
> Date: 2026-12-26

The server's side of garam ADR-0424.

## Context

A cluster bot's engine may suggest what the person says next, and its
process sends the suggestion with the answer. It is drawn from the
conversation, so it is as private as the conversation, and it is worth
nothing once the person has written. The process that takes a bot's
reply (`serve machine`) is not the one that answers a person's read
(`serve api`), and each runs in several copies.

## Decision

1. **No row, no log, no audit event holds a suggestion.** The process
   that took the reply announces it with `pg_notify` on
   `garam_chat_suggestion`, and every `serve api` process holds the
   latest of each conversation in memory, of 10,000 conversations at
   most and for a day. It is handed between the servers sealed and
   stored nowhere. Deleting a chat is announced the same way, so that
   every process drops what it holds of it.
2. **It is given to the person of the conversation alone:** on the
   latest page of their own chat with the bot, to their own browser
   session (no delegated token), and only while the message it follows
   is the last one.
3. **A person stops it per chat** (`ChatSettings.suggest`,
   `org_chat_settings.suggest_off`), on unless they turned it off. A
   turn says whether its person sees suggestions, so a bot is not asked
   for one nobody reads, and a reply's suggestion is dropped where they
   do not. They may stop it before the first message, and deleting the
   chat leaves it stopped. The setting goes with the person's account.
   A deleted bot's chat keeps it, with the name and the archiving set on
   it, which the person still changes.
4. **Only a line of at most 500 bytes in which every character is seen
   as itself is passed on**, and a suggestion that cannot be announced never refuses
   the reply.

## Consequences

- A restart of `serve api`, or a gap in its database connection, loses
  what it held. The chat then shows no suggestion until the next answer.
- A screen that reads the answer before the announcement arrives shows
  none until it reads again.

## Rejected alternatives

- **A sealed column beside the answer.** It would reach every process
  and survive a restart, and it would keep what the person never said in
  backups.

## Signs the decision was wrong

- A person reports that a suggestion the bot made does not show.
- A second kind of process has to read suggestions.
