# ADR 0304: The desktop reads the LLM gateway's usage and limit events from mvmd's event log and shows each bot's model usage of a model key as information

> Status: accepted
> Date: 2026-12-14

Drafted for #2740, which reserved 0304.

## Context

- **What ADR-0247 decided.** A model API key reaches a bot through the
  LLM gateway inside `mvm-egress`, which reports the events
  `machine.llm-usage` `{binding, model, requests, inputTokens,
  outputTokens, refused}` and `machine.llm-limit`
  (`garamsh/mvmd#1029`). Model use is only shown, and never counted in
  a plan limit.
- **What the hub had.** #2731 gave a model key its provider, its
  allowed models and the owner's limits, and left usage out: the hub
  read no Machine event at all, and the Secrets screen said it showed
  no model usage. Only the daemon's mvmd provider reads the Machine
  API's event log (`GET .../events`), for its Machines' status.
- **What garam can see of the events.** The `lib/machineapi` version
  garam builds against lists only the event types `status` and
  `deleted`, and its client skips every other field; mvmd#1029 is not
  readable from garam's side. The issue gives the usage event's fields.

## Decision

1. **The hub reads the event log itself, as the caller it already
   is.** `mvmd.Events` sends `GET .../events` over the same mutual TLS
   the gateway's calls use and reads the log's JSON itself, since the
   client library drops the gateway's fields. It takes an event whose
   type is `llm-usage` or `machine.llm-usage` as usage and `llm-limit`
   or `machine.llm-limit` as a limit reached, with `binding`, `model`,
   the four counts and, for a limit, `limit`, and skips every other. A
   PC that does not run mvmd for garam is asked nothing.
2. **A binding names one bot's copy of one model key.** The event's
   `binding` is taken as the name of the caller's secret the Machine
   binds, which for a copy kept for a bot is `secret.GatewayName(id,
   bot)` (ADR-0296). So the hub reads the secret and the bot from the
   binding, and never from the Machine's name.
3. **Each usage event is counted once, summed by binding and model.**
   The counts are taken as what the binding used since its event
   before. The hub reads after the cursor the last read answered, so
   no event is counted twice; a cursor the log no longer keeps (410
   `cursor-expired`) forgets every count and reads the log again from
   its start. A limit event keeps the last limit reached and when.
4. **The counts live in memory and are rebuilt at every start.**
   `secret.Ledger` holds them; `app.LLMUsage` reads the whole log at
   the app's start and then each minute, beside the daemon's link.
   What the screen shows is what mvmd's event log still keeps, and
   each model's line says since when. Nothing is written to `hub.db`.
5. **The Secrets screen shows a model key's usage under each bot given
   it, as information.** Each bot's line lists, by model, the requests,
   the tokens in and out, the requests refused, since when, and the
   last limit it reached, with a note that the usage is the gateway's
   report and never counts toward a plan. A bot whose binding reported
   nothing shows nothing; an HTTP secret or a secret of another kind
   carries no usage.
6. **No count enters a plan limit.** The ledger is read by the
   secrets' list alone; nothing the platform or a plan reads is fed by
   it.

Rejected:

- **Having the daemon forward the events over interface 12.** The
  daemon already reads the log, but the usage is the owner's
  information on the PC; a new interface would carry what the hub can
  read with the caller it holds.
- **Keeping the counts in `hub.db`.** A table and its cursor would keep
  usage past what mvmd's log keeps, at the cost of a migration for
  information only; the owner decides on #2740 whether that is wanted.
- **Mapping a Machine's name to its bot.** The daemon's workspace names
  are digests of the place, the bot and the attachment; the binding
  already names the bot.

## Consequences

- An owner with a model key given to a bot on mvmd sees, under that
  bot, what it used of each model, as soon as the gateway reports it
  and the hub's next minute comes.
- Usage older than mvmd's event log keeps is no longer shown after a
  restart.
- Until the hub puts model keys in the gateway (#2796), no binding of a
  model key exists, so the screen shows usage only once that lands.

## Signs the decision was wrong

- mvmd#1029 reports running totals rather than counts since the event
  before, so the hub's sums grow too fast; the ledger would then keep
  the latest event of each binding and model instead.
- The gateway's `binding` turns out to name something other than the
  caller's secret the Machine binds, so no usage reaches a bot.
- Owners want usage over a month or longer than the log keeps.
