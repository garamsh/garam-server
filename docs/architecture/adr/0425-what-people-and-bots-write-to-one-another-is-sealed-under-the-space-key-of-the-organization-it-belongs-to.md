# ADR 0425: What people and bots write to one another is sealed under the space key of the organization it belongs to

> Status: accepted
> Date: 2026-12-26

## Context

[ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
seals what a Cowork page says under a space key of its organization, and
[ADR-0418](./0418-a-chat-turn-keeps-its-works-name-steps-and-output-sealed-and-is-stopped-through-a-request-its-bot-holds.md)
the words of a chat turn's work under the same key. A chat, a mail and a
message between bots say as much as a page does, and are read by the
same members.

## Decision

1. **The text of every message is sealed in its store**: a chat message
   and the name a person gives a chat, mail to a bot, to a seat and to a
   team with its answers, the subject and the body of an organization's
   mail, and the body of a message in the queue between bots. Who wrote
   to whom, when, and in answer to what stay readable, since the
   database orders and authorizes by them.
2. **The key is the space key of the organization the row belongs to.**
   For a message between two organizations that is the one that receives
   it. No person's key and no key of a bot is used, and a bot is given
   none: garam opens a text to answer whoever may read it.
3. **Each row has a key of its own**, derived for the row's identifier
   with an information string no page and no turn's work uses. A sealed
   text is bound to its organization, its row, its column and the key's
   version, and a chat message to who sent it and to whom, so one moved
   anywhere else does not open. Mail at a seat and with a bot is one
   place, so what waits at a seat goes to the bot that comes as it
   stands.
4. **A row holds its text in one form.** A column beside the sealed one
   says which version of the key it is under, 0 for a text that is not
   sealed, and the database refuses a row that mixes the two. An earlier
   row is sealed by the pass of ADR-0379, and a rotation seals these
   rows again as it does the Cowork's. A version of the key stays while
   a row is under it.
5. **A key that cannot be had is an error.** Nothing is stored in
   plaintext in its stead, nothing is shown as empty, a deletion that
   would tell of a text waits, and a message or a turn that could not be
   opened for want of its key spends none of its attempts. The answer is
   503.
6. **A text that does not open where it stands is a damaged row alone.**
   It reads as empty beside the others, its table and identifier are
   logged and never its text, and it holds back nothing: a queue hands
   out the next message, and a chat turn is ended with the notice that
   it went unanswered.
7. **The key is asked for outside every transaction**, as for the
   Cowork, and `serve machine` holds the root key's setting as `serve
   api` does, under a role that may wrap and unwrap and nothing more.
8. **The database writes no text of its own from a sealed one.** What a
   deleted seat's mail says when it is told of is written by the store,
   sealed. The trigger that tells of a seat the database itself deletes
   says only that the mail was not delivered.
9. **A sealing is checked by opening every row**, `garam cowork check`,
   which ends with an error for a row in plaintext, one that does not
   open, and a table of messages that holds fewer rows than were
   counted before.

## Consequences

- Reading a page of messages takes one transaction and a derivation for
  each row, a few milliseconds for two hundred.
- The database can search no message. None of garam's routes does.
- Losing the root key loses every message with every page.
- The seal protects the database, its log and its backups, and not
  against who holds the root key or runs garam.
- A release from before the sealed columns reads a sealed message as
  empty, so it never runs beside or after one that seals before the
  messages are unsealed ([deployment-needs.md](../deployment-needs.md)
  §Cowork root key).
- An organization that is deleted takes its messages and its keys in one
  transaction. A backup holds both, the key wrapped, as long as it is
  kept.

## Signs the decision was wrong

- Reads of chats that answer 503 while the database is well.
- Rows logged as not opening in an organization whose key opens others.
- A release that must be gone back from faster than its messages can be
  unsealed.
