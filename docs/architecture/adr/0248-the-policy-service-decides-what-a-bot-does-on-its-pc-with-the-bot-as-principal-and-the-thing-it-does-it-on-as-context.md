# ADR 0248: The policy service decides what a bot does on its PC, with the bot as principal and the thing it does it on as context

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decision 3: the bot's permit is the worker role rather than a
> system permit; the actions and the batch stand)
> Date: 2026-12-12

Drafted for #2760, which blocks #2708. The number is the one the issue
names. It is the platform half of the decision #2708 settled; the
desktop half, with a bot ADR, follows that issue.

## Context

- **What #2708 decided.** An organization's policy over a bot of a
  joined organization is checked at garam.sh by the policy service,
  the only evaluator of an organization's policy, and the desktop asks
  it for the bot as principal over the bot's tools, sites and secrets
  in one batch (bot ADR 0074, "Signs the decision was wrong").
- **What the platform could not answer.** `Iam::Bot` is a principal
  type, but the `iam` manifest holds no action for a tool call, a site
  reach or a secret use, and `checkPermissions` decides for the
  signed-in person alone. Chat, mail and wake are the one case the
  manifest holds: `iam:message.send` between bots.
- **What a tool, a site and a secret are.** Each is a name the PC
  holds: a connector's tool, a host in a declaration's
  `permissions.egress`, a secret in the PC's keychain. The platform
  keeps no record of any, and the policy service reads its entities
  from the store the platform's feed fills from its own tables, so a
  resource entity for each would need a table and a feed per kind and
  would hold a host or a name the PC never told garam of.

## Decision

1. **Three actions of the `iam` manifest: `bot.tool-call`,
   `bot.site-reach` and `bot.secret-use`.** Each applies to a `Bot`
   principal and a `Bot` resource, the bot asking about itself, and
   declares a context of one string: `tool`, `site` or `secret`. No
   role holds one, as no role holds `bot.watch`.
2. **The thing is the context, not an entity.** A policy names it as
   `context.tool`, `context.site` or `context.secret`, so an
   organization forbids one site or one tool and leaves the rest. No
   `Tool` or `Site` entity type is added: nothing feeds one, and the
   `Bot` entity is already fed (ADR-0189). A question that omits the
   context its action declares is refused by the schema, which keeps a
   forbid on the context from failing to evaluate and being skipped.
3. **A system permit is the default and an organization narrows it.**
   `bot-pc-actions` permits the three for a `Bot` on a `Bot`, as
   `bot-message-send` does for a send (ADR-0024), so a bot nobody has
   written a policy for goes on as it did, and tenant isolation holds
   the organization boundary. A forbid of the organization denies; a
   permit of the organization adds nothing the system permit did not
   hold.
4. **`checkBotPermissions` asks them in one batch.**
   `POST /orgs/{org}/bots/{bot}/permission-checks` takes one to fifty
   pairs of an action (`tool-call`, `site-reach`, `secret-use`) and a
   target, and answers `allow` or `deny` for each in the order asked,
   never why. The caller is a person who holds `iam:bot.read` on the
   organization, as for a bot's availability (ADR-0197); a bot of
   another organization and one declared nowhere are 404. Each pair is
   put to the policy service as a probe, the bot as subject and
   resource and the target as context, in one `Evaluations` call
   (ADR-0148 item 2).
5. **The platform's decision client carries a question's context.**
   `policydecision.Question` gains `Context`, which the gRPC client
   sends on `Evaluate` and on each entry of `Evaluations`; the policy
   service already took one.
6. **The answer decides nothing by itself.** It reads a decision and
   grants nothing: where a PC enforces it, and how it combines with
   the PC's own rules, is the desktop's and the bot's (#2708).

## Consequences

- The desktop can ask for every tool, site and secret a bot holds in
  one request, and an organization's forbid reaches them without a
  platform change per kind.
- An organization's policy document can name `context.site`, which the
  policy editor does not suggest yet; a forbid written by hand works.
- The catalogue (`lib/grn`), the SDKs and `garam` carry the route and
  the three actions.
- The route answers for a bot's own decision with a person's
  authorization. A person who may read bots learns whether a forbid
  covers a target, and never which policy holds it.

## Signs the decision was wrong

- Organizations need to grant by something about a site or a tool
  beyond its name, such as a group of sites, which a context string
  cannot carry and an entity could.
- A policy needs to differ by the thing's owner or its organization,
  which only an entity holds.
- A check by the person cannot stand in for the bot where the
  organization limits who may see another bot's decisions.
