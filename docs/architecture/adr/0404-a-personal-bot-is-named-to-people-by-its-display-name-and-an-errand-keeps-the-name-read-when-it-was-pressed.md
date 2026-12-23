# ADR 0404: A personal bot is named to people by its display name, and an errand keeps the name read when it was pressed

> Status: accepted; adds to ADR-0395 (decisions 9 and 18)
> Date: 2026-12-23

## Context

[garam ADR-0401](https://github.com/garamsh/garam/blob/082ac962ff16986c8827012a25f0257502dc38fd/docs/architecture/adr/0401-a-personal-bots-record-holds-a-display-name-which-is-what-people-read-as-the-bots-name-and-decides-nothing.md)
has a personal bot's declaration carry `displayName`, shown to people in
place of `name`. An errand (ADR-0395) is the one place this server names a
personal bot to anybody but its owner, and its row keeps the bot's name
beside the GRN, so that what a bot wrote names it after it was deleted.

## Decision

1. **`personal_bots.display_name` holds it**, null where the last
   declaration carried none. Every declaration writes it, one that takes
   or finds a record of a PC too.
2. **An errand keeps the display name, or else the name, as it stood when
   it was pressed.** A rename later changes no errand, as a rename of
   `name` never did; the next press keeps the new one.
3. **Nothing is found or decided by it.** A record is found by owner,
   name and PC, and a bot by its GRN.

## Consequences

An errand pressed before the bot's PC declared a display name goes on
showing `name`. A server of before reads no `displayName` in a
declaration and keeps none.
