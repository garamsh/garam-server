# ADR 0237: The default bot cluster counts an organization's bot-hours at the bot-token exchange and stops it at a limit the deployment configures

> Status: superseded by
> [ADR-0326](./0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md);
> which instance is the default cluster, left open here,
> decided by
> [ADR-0246](./0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md)
> Date: 2026-12-12

Drafted for #2484. The coordinator reserved 0237 and platform migration
000101 for it.

## Context

- **What #2484 asks.** The default bot cluster on garam.sh is free,
  with a usage limit per organization, conservative by default and
  changeable by setting. The decision of how bots are stopped and how
  the organization is told at the limit is recorded here. Done when
  usage is counted per organization, the limit is enforced, and the
  organization is told before and when it reaches the limit.
- **What exists.** A bot runs on a cluster whose connector holds an
  instance of garam-bot-connector
  ([ADR-0192](./0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)).
  The connector exchanges its instance's token for a bot's token
  ([ADR-0189](./0189-a-bot-is-a-principal-of-its-own-and-its-token-is-exchanged-by-the-connector.md)),
  which lives `BotTokenTTL`, one hour. Nothing yet says which cluster
  is the default one: #2481 builds the cluster's own provisioning and
  has not landed.
- **What the front end needs.** The Store shows an organization its
  usage, so the count and the limit are readable through the API.

## Decision

1. **The unit is a bot-hour: one bot-token exchange that placed a
   bot, on a metered instance.** A token lives one hour, and a
   connector exchanges again for each hour a bot runs, so the exchange
   is the one place where garam sees a bot run and can refuse it.
   An exchange that fails before the bot is placed (a refused proof, no
   live `Bot` declaration, an installation that does not host bots)
   counts nothing: the token is kept first and the hour counted after
   it, so a write that fails spends none, and the value is handed out
   only once it is counted. An instance is metered when `instances.metered` is
   true; every other instance counts nothing, so only the default
   cluster is limited.
2. **A month is the calendar month in UTC.** `bot_usage` keeps one row
   an organization and month. Counting and the limit check are one
   statement (`INSERT … ON CONFLICT DO UPDATE … WHERE hours < limit`),
   so concurrent exchanges cannot pass the limit between a read and a
   write.
3. **The limit is configuration, with an organization's own over it.**
   The deployment sets `GARAM_BOT_USAGE_DEFAULT_HOURS` and
   `GARAM_BOT_USAGE_WARN_PERCENT`; the chart's `botUsage.defaultHours`
   and `botUsage.warnPercent` carry them to both processes. The binary
   has no value in code, both unset means nothing is metered, and it
   refuses one without the other. The chart does not leave them empty:
   it sets 100 bot-hours a calendar month and a warning at 80%, which
   is one bot running about four days, a conservative free allowance
   that a deployment changes in `values.yaml`. A row of `bot_usage_limits`
   replaces the default for one organization. The deployment writes
   it with `garam bot-usage limit <org> <hours|clear>`, and puts an
   instance on the default cluster with `garam bot-usage meter
   <instance-grn>`; no route writes either, so an organization cannot
   raise its own limit.
4. **At the limit the exchange is refused and the organization's
   tokens on the cluster are revoked.** The exchange that would be the
   hour past the limit is answered 400 `invalid_request`, as every
   exchange garam will not grant is, with a description that names the
   limit, and the
   bot tokens of that organization's metered instances are deleted, so
   a bot stops at its next call rather than at the end of its hour.
   Other organizations' tokens, and the organization's tokens on
   instances that are not metered, are not touched. Declarations are
   not tombstoned: the organization's bots stay declared, and the next
   month's first exchange runs them again.
5. **The organization is told three times a month, each once.** A
   notice is a row of `bot_usage_notices` (organization, month, kind),
   inserted if absent, so a repeated crossing tells nothing again:
   `warning` when the count first reaches the warning share of the limit
   (never the limit itself, so the warning comes before it),
   `limit` when it first reaches the limit, and `stopped` when the first
   exchange is refused. Telling is the record plus the API: the
   organization reads the notices, with the count and the limit, and
   the Store shows them. Mail is not sent: garam has no mail
   channel for an organization, and the Store is where usage is
   read.
6. **The API is `GET /orgs/{org}/bot-usage` (`getBotUsage`).** A member
   holding `iam:bot.read` reads the month's `hours`, `limit`, `state`
   (`ok`, `warning` or `limit`) and the notices kept. A server with no
   limit configured answers 503, since there is no metering to report.

## Consequences

- Setting the limit is a deployment act: changing the default is a
  rollout of the chart, an organization's own limit is a command.
- A bot-hour is counted at the exchange, not at use: a bot that holds a
  token and does nothing for the hour still counts it, and a token
  minted just before a month ends counts for the month it was minted
  in.
- Which cluster is the default one is the deployment's: `meter` names
  an instance. When #2481 provisions the default cluster's instance it
  sets the flag at creation.
- The Store's usage screen reads `getBotUsage`; it is a front-end
  change of its own.

## Signs the decision was wrong

- Organizations ask for a unit other than the hour a bot is placed
  (CPU time, a bot's running minutes), which the exchange cannot see.
- Revoking tokens at the limit stops bots the organization needed
  finished; a grace of one hour would then be a decision for a new ADR.
- A notice by mail is wanted: the record here is then the trigger, not
  the channel.
