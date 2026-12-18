# ADR 0341: garam keeps each model usage event a cluster's connector reports once, for a bot placed on it, and shows the month's totals as information

> Status: accepted
> Date: 2026-12-18

Drafted for garamsh/garam#3103. The wire is REP-14 of
cluster-connection v1alpha1 (release 0.12.0, garamsh/garam#3114); the
connector's side is garam-bot-operator ADR 0119; the sender is the
egress gateway of garamsh/sluice (its ADR 0006).

## Context

- An organization's bots run on its own clusters (garam root
  ADR-0325), and their model calls leave through the cluster's egress
  gateway, which counts each workspace's requests and tokens a minute
  and records each limit of a model route it refused a call under.
- The connector now carries those events in its reports, each with
  the Bot declaration it names, until garam accepts one (REP-14). A
  report may carry an event garam already took, if garam's answer did
  not reach the connector.
- The desktop already shows a bot's model usage of a model key as
  information, never in a plan limit (ADR-0304), and garam has no plan
  or limit counted in bot run time (ADR-0326).

## Decision

1. **Each event is kept once, apart from the report.** `ParseReport`
   checks `usage` with the interface's own `CheckUsage` (400 for a
   malformed item, the types it does not know dropped), and the
   service keeps the events in `bot_model_usage` (migration 000154),
   one row an event, unique by the reporting instance, its source and
   its id, before the report itself; the kept report holds none. An
   event is kept whether or not its report replaces the one kept
   (REP-5), since an event taken is a change of its own.
2. **Only a Bot declaration placed on the instance is kept** (REP-8):
   the event's declaration is asked after with the report's other
   identifiers, and the row is written only where `bot_declarations`
   holds a `Bot` of that identifier on the instance. Its bot is that
   declaration's, and its month the event's time's, UTC.
3. **The month's totals are a browser read.** `getBotModelUsage`
   (`GET /v1/orgs/{org}/bot-model-usage`, `iam:bot.read`) answers, per
   bot, route and model, the requests, the tokens in and out, the
   requests refused, the limits reached and the last of them.
4. **A limit reached is an event of the organization; a usage minute
   is not.** The organization's event list (ADR-0282) reads
   `bot_model_limit` off `bot_model_usage`'s limit rows, naming the
   bot, its declaration's name, and `<route> <model> <limit>`. Usage
   minutes appear only as totals (the recommendation on #3103, marked
   for the owner's decision).
5. **The bot's page shows its usage as information**, worded as the
   desktop's Secrets screen words a bot's usage (ADR-0304): per model
   and route, the counts, the limits reached, and a note that the usage
   is the gateway's report and never counts toward a plan. Nothing
   garam decides reads the counts.

Rejected:

- **Every usage minute as an organization event.** One line per bot,
  model and minute would bury the events an administrator acts on.
- **Keeping the events inside the report.** The report is replaced
  whole (REP-1), and an event must outlive the report it came in.
- **Folding the totals into `getBotUsage`.** Its answer would hold two
  arrays, and the CLI's table for it would lose its rows.

## Consequences

- An organization's administrator sees, on an org bot's page, what it
  used of each model this month, and on the overview each limit it
  reached.
- The cluster fixture gains `usage <grn>`, a read of one record's kept
  events, which the conformance suite's REP-14 tests sum.
- The rows are kept with no expiry; a retention, if wanted, is a later
  decision.
