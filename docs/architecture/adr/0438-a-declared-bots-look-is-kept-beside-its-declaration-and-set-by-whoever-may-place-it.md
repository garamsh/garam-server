# ADR 0438: A declared bot's look is kept beside its declaration and set by whoever may place it

> Status: accepted
> Date: 2026-12-27

## Context

- A registered bot is drawn with the look its owner's PC says. A bot the
  organization declares on a cluster had none, so every screen drew it
  from its name.
- A declaration's next generation is applied by the cluster, which starts
  the bot again. A look changes nothing the bot does.

## Decision

1. **garam keeps the look itself, by the bot's GRN.** It is no member of
   the declared object, writes no generation and no connector is told.
   It reads as the registered bot's look does, and nothing is decided by
   it.
2. **`setDeclaredBotLook` asks `iam:bot.read` in the organization and
   `iam:bot.place` on the instance the bot is declared on.** Unlike
   writing the declaration, it does not ask whether the installation may
   run a bot, since it runs none. A registered bot's look stays its
   owner's (`setBotLook`).
3. **The answers that list the bot carry it**: `listChatBots`,
   `listContacts` and `searchContacts`; the contacts carry a
   registered bot's look too, at its seat.

## Consequences

- A deleted declaration's look stays in its row. Its identifier is never
  another bot's, so nothing draws it.
- A declared bot carries no look between two installations of garam by
  its declaration alone.
