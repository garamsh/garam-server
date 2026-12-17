# ADR 0259: The policy service decides for the bot registered with an organization and no other

> Status: accepted; amends ADR-0248
> Date: 2026-12-13

Decided for garamsh/garam#2777, the platform half of bot ADR 0082.

## Context

- ADR-0248 let a person who holds `iam:bot.read` ask the policy service
  about "a bot" of the organization: `bot.tool-call`, `bot.site-reach`
  and `bot.secret-use` with the bot as principal and resource.
- Since ADR-0251 the bot an organization holds is a registered bot, a
  principal of its own with its own slug, and the owner decided that an
  organization's rules bind only that bot (garamsh/garam#2481, comments
  7654545498 and 7654670161).

## Decision

1. **The route's bot is one the organization holds.** `{bot}` names a
   bot the organization holds a declaration of (ADR-0248 decision 4), or
   else a bot registered with it and active, by the slug of its
   registration; the question's principal and resource are that bot's
   GRN. A registration still waiting or ended, and a member's personal
   bot the organization holds nothing of, are 404, as any bot declared
   nowhere. The organization's policy therefore reaches no bot but one it
   holds.
2. **The three actions bind the bot, not its owner.** A forbid of the
   organization on `Bot` denies the bot's action and reaches nothing of
   the member's own bots.

## Consequences

- Before this a registered bot was in no table the route read, so the
  desktop could not ask for it.
- The desktop asks by the registration's slug and treats a 404 as a
  denial (bot ADR 0080 decision 5).

## Signs the decision was wrong

- An organization needs to forbid the member's own bot, which would be
  a separate consent of the member and not this route.
