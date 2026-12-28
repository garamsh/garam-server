# ADR 0472: The server takes and answers no name of a PC bot's work

> Status: accepted
> Date: 2026-12-28

Supersedes in part
[ADR-0418](./0418-a-chat-turn-keeps-its-works-name-steps-and-output-sealed-and-is-stopped-through-a-request-its-bot-holds.md)
(decision 11).

## Context

- ADR-0418 decision 11 had a PC send the names its bots gave their
  works, kept sealed for their owner, who read them on the web.
- garam ADR-0476 decision 9 has a PC send garam no name of a work: the
  web no longer shows them, and no released app sent one. garam's API
  has `reportMyWorkNames` and `listMyWorkNames` no more.

## Decision

1. **The server takes and answers no name of a PC bot's work.** The two
   routes, the store and the sweep of what was past its time are
   removed, and a PC's report of what its bots do marks nothing else
   heard.
2. **The tables stay for one release**, so that the one before can be
   gone back to; the release after drops `bot_work_names` and
   `bot_work_pcs`.
3. **While they stay, their rows are kept as any sealed row is.** A
   space key's change seals them again, a key is deleted only once no
   row is under it, and they go with the account, the sign-in and the
   bot they belong to, as their schema has it.

## Consequences

- A row the release before wrote stays past its hour until the tables
  are dropped, and no route answers it.
- What ADR-0418 decides of a chat turn's own work stands.
