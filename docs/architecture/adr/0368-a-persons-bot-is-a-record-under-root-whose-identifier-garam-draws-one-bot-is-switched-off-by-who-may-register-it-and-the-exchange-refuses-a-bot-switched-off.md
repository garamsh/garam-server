# ADR 0368: A person's bot is a record under root whose identifier garam draws, one bot is switched off by who may register it, and the exchange refuses a bot switched off

> Status: accepted
> Date: 2026-12-21

This builds the records
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 1 and decision 9 ask for, on the operations garamsh/garam#3257
added to the platform spec.

## Context

- **A bot's owner was read for two kinds alone.** The exchange read a
  declared bot's owner as its organization and a registered bot's as
  the member who registered it. A personal bot outside any
  organization had no record, so it could not be owned.
- **No bot could be switched off and on again.** A tombstone and an
  ended registration are both final, and ADR-0362 decision 9 names one
  bot switched off as the third switch the exchange reads.
- **Who may switch an organization's bot is not a new question.** The
  owner and administrator roles hold `iam:bot.register` on the
  organization's bots, and `role-bot-owner` holds it on the one bot its
  member registered (ADR-0351). The policy schema is another worker's
  change at the same time.
- **ADR-0362 decision 1 keeps a declared bot's GRN its declaration's
  id.** An alias that garam draws for it would change every GRN
  already written.

## Decision

1. **A person's bot is a record under `root`.** `personal_bots` holds
   its GRN, `grn:root/iam/bot/pb-<32 hex>` drawn from sixteen random
   bytes so it carries nothing of the name, its owner, a person whose
   deletion takes the record with it, a name of 1 to 128 characters
   with no NUL, when it was declared and when it was switched off.
   A person declares one from their session at `POST /v1/me/bots`
   and holds at most 50, the 51st answered 429.
2. **A person reads and changes their own alone.** `/v1/me/bots`
   lists them, `/v1/me/bots/{bot}` deletes one and
   `/v1/me/bots/{bot}/switch-off` switches one off (PUT) and on
   (DELETE). The owner is read off the record, so another person's bot
   is 404 and no policy question is asked. A caller that is no person
   is refused.
3. **An organization's bot is switched under `iam:bot.register` on
   it.** `bot_switch_offs` holds one row per bot switched off, keyed by
   its GRN, with when, and goes with its organization.
   `/v1/orgs/{org}/bots/{bot}/switch-off` reads (GET), sets (PUT) and
   clears (DELETE) it. The bot is one the organization holds: a live
   declaration placing it on one of its instances or a registration of
   it that has not ended. Any other identifier is 404, read only once
   the caller is a member. A repeat keeps when it was first switched
   off.
4. **The exchange refuses a bot switched off**, of any kind, with
   `invalid_request`, after reading its owner: a declared bot's is its
   organization, a registered bot's the member who registered it while
   they are a member and it is active, and a personal bot's its person
   while the record stands.
5. **A declared bot's GRN stays its declaration's id**, as ADR-0362
   decision 1 has it; garam draws an identifier only for a new
   personal bot. The alias is left to the gaps list's B1 row.

## Rejected alternatives

- **A new action, `iam:bot.switch`.** It would change the policy
  schema, which another worker is changing, and grant nothing the
  register action does not already: who may register or end a bot may
  stop it.
- **A switch column on `registered_bots` and on the declarations.** A
  declared bot has no row of garam's but the instance's declaration,
  which the instance rewrites; one table keyed by GRN serves both.
- **An identifier taken from the name.** It would carry a person's
  words into every token's `act`.
- **A personal bot under an organization.** ADR-0323 keeps a
  person's bot outside every organization.

## Consequences

- The exchange answers each switch of ADR-0362 decision 9: the device
  cut (its subject token no longer live), the owner ended (the
  registrant left, the registration ended, the person deleted) and the
  one bot switched off.
- garam's own routes do not yet read the switch, which ADR-0362
  decision 9 says they do on every request: a bot switched off keeps
  the tokens of the two older exchanges until they lapse.
- A member suspended under ADR-0366 is read by the exchange only once
  that change reads suspension in the owner's standing.
- A desktop declares no personal bot yet; the route is the record it
  will declare through.
