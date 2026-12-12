# ADR 0262: The desktop records the organization of each mail, chat message and document a bot handles

> Status: accepted; amends ADR-0253
> Date: 2026-12-13

Decided for garamsh/garam#2786, which #2785 left open. The decision is
the owner's in
[#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
point 2: a mix of organizations' material is shown and never blocked.

## Context

- ADR-0253 shows a notice on a bot that has handled material of more
  than one organization. The PC kept no organization on mail, chat or
  documents, so the notice counted the organizations of delivered orders
  alone and a bot that read two registered bots' mail showed none.
- Organization material reaches a bot in three ways on this PC: mail and
  chat that pass between a bot and a registered bot (ADR-0258), the
  result of a task a registered bot was given, and a document a
  registered bot made, which a personal bot reads through the hub's
  tools.

## Decision

1. **The PC keeps one row per bot, kind and item: the organization it
   came from.** `bot_material` holds `mail`, `chat` and `document` items;
   the same bot handling the same item again adds nothing.
2. **A message is of the organization of the registered bot on either
   side.** It is recorded for each bot it passes between, under the
   registered bot's organization, and under a registered bot's own
   organization for that bot. A message between two bots of no
   organization, or with a person, records nothing.
3. **A document is of the organization of the registered bot that made
   it.** It is recorded for a bot when the bot creates it, or reads or
   writes it through the hub's document tools.
4. **Recording happens where the item is kept**: the messages'
   repository (a send, a release from a hold, a task's result) and the
   hub's tool calls. A record that fails is logged and the item stands:
   the notice is shown and nothing is refused on it.
5. **The notice counts the union** of these organizations and the ones
   of delivered orders.

## Consequences

- Items handled before this change carry no organization; the notice
  counts them from now on only.
- A document a registered bot made that a personal bot opens through the
  documents screen is not recorded, since the screen is the owner's and
  not a bot's.

## Signs the decision was wrong

- A bot shows the notice for material the owner did not expect it to
  have handled, which would mean the record's reach is wider than what
  a bot reads.
