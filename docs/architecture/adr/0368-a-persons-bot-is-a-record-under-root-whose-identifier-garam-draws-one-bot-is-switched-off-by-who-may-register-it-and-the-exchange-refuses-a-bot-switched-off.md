# ADR 0368: A person's bot is a record under root whose identifier garam draws, one bot is switched off by who may register it, and the exchange refuses a bot switched off

> Status: accepted; amends ADR-0367 decision 3; decision 3's action for
> switching a bot off and on amended by
> [ADR-0392](./0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md);
> added to by
> [ADR-0395](./0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
> (decision 7: a personal bot works under an errand its owner gave, and
> is still no actor of a question, not built)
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
  member registered (ADR-0351).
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
5. **The exchange reads a registrant's suspension.** The member who
   registered a bot is its owner only while they are not suspended
   (ADR-0366): `OwnerOf` answers a suspended registrant's bot as no
   one's, so an exchange for it, from a desktop or a cluster, is
   refused as `invalid_grant` and `invalid_request` as for a bot whose
   registrant left. A desktop's exchange answers a bot switched off as
   `invalid_grant` too, so it learns nothing of which bots are off.
6. **A switch is read under the organization it is set in.** The
   store takes the organization with the bot and reads and writes
   `bot_switch_offs` where both the bot and its organization match, so
   a bot of another organization is `ErrBotNotFound` and never read
   or written under a name that is not its own. A switch goes with its
   bot: a registration that ends or is deleted, and a declaration that
   is tombstoned or deleted, delete its row, so a bot declared again
   under a freed identifier starts switched on.
7. **The policy service refuses an actor that is not the subject's
   bot** (ADR-0367 decision 3, which this completes). A `Bot` entity
   carries an optional `owner`, the `User` who registered it, and the
   platform's feed sends it from `registered_bots`. Where a question
   names an actor, the service reads the bot's `owner`, or its `org`
   where it has none, and refuses the question unless that is the
   subject: a person's question accepts only a bot that person
   registered, an organization's only a bot it declared. A bot the
   store does not hold is refused too, so a personal bot, which has no
   `Iam::Bot` because it sits under no organization, acts for no
   question here. What an outside service asks reads no entity of this
   store and is held to its registration alone. A scoped caller cannot
   write an `owner`, as a `User` lies outside every organization.
8. **A declared bot's GRN stays its declaration's id**, as ADR-0362
   decision 1 has it; garam draws an identifier only for a new
   personal bot. The alias is left to the gaps list's B1 row.

## Rejected alternatives

- **A new action, `iam:bot.switch`.** It would add an action to the
  policy schema and grant nothing the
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
- A member suspended under ADR-0366 is refused at the exchange as the
  owner of the bots they registered (decision 5); garam's own routes
  read suspension through the member's role link, which the suspension
  already stops.
- A bot's owner reaches the policy service by the feed, so a registered
  bot is refused as an actor until the feed has sent it with its owner;
  the migration marks each registered bot to send it again.
- A desktop declares no personal bot yet; the route is the record it
  will declare through.
