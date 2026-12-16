# ADR 0314: The desktop keeps a model key for each bot given it as an llm secret of mvmd's Machine API, and the daemon hands the bot's engine the LLM gateway and a placeholder drawn for its Machine

> Status: accepted;
> its Machine part superseded by [bot ADR 0095](../../../bot/docs/architecture/adr/0095-an-organizations-cluster-reaches-mvmd-through-one-agent-sandbox-provider-and-the-machine-resource-and-its-paths-go.md)
> Date: 2026-12-14

Drafted for #2796. It follows the decision on #2715 (2026-12-12 11:04
and 11:12) and mvmd ADR 0111 (garamsh/mvmd#1029). It builds the model
key's route that ADR-0263 decision 3 left to #2796, and amends ADR-0247
path 1 in part: `allowedModels` is no longer optional, as the gateway
takes a key only for the models it names.

## Context

- A model key is a secret of the kind `model` (ADR-0247): a provider,
  Anthropic or OpenAI, which fixes its one site, the models it allows
  and the owner's own limits. Until now the hub gave it to a bot only
  in an environment variable, so on mvmd the key sat in the Machine.
- mvmd's LLM gateway takes a model API's key as a secret of the
  provider `llm`, from Machine API spec release 12, and puts it in a
  model request a Machine sends to `http://<gateway>:8090/llm/<secret>/`
  with its binding's placeholder as its key, only for a model the
  secret allows, 1 to 64 of them, within its limits (mvmd ADR 0111).
  The `llm` field is bound into the seal.
- The hub already keeps each HTTP secret for each bot as a caller-owned
  secret, sealed to the setup's gateway key, and hands the daemon each
  bot's bindings (ADR-0296, ADR-0297). It reads the LLM gateway's usage
  of each such secret from the event log (ADR-0304).
- Claude subscription tokens are never put in mvmd (#2715, 2026-12-12
  11:12): a subscription stays the owner's login.

## Decision

1. **A model key names its models.** It allows 1 to 64 models, each
   1 to 128 visible ASCII characters with no quote or backslash, as the
   gateway reads one; an empty list no longer means every model. The
   Secrets screen says so. A key kept from before has no copy in mvmd,
   and `SyncGateway` answers `secret.ErrNoModels` naming it until the
   owner names its models.
2. **The hub keeps a copy of a model key for each bot given and
   allowed it**, named by `secret.GatewayName` as an HTTP secret's is,
   as an llm secret: `provider: llm` with `llm: {provider,
   allowedModels, limits}`, the models sorted and the limits sent only
   where one is set, its provider's host as its one host, sealed as any
   value is. A Machine API before release 12 is refused with
   `mvmd.ErrRelease` before anything is sent. The usage ADR-0304 shows
   is that copy's.
3. **A bot on mvmd is given no model key.** `Environment` leaves the
   key out of the variables of a bot whose requests go through the
   gateway; any other bot is given the key as before.
4. **The binding names the model API and no placeholder.** The hub
   hands it in the link as `{"secret", "hosts", "model"}` (interface
   12's LINK-6, release 0.20.0), and only to a daemon of that release.
   The daemon draws a placeholder for each Machine and hands the bot's
   engine the gateway's URL and that placeholder as its model token
   (garam-bot ADR 0092).

## Consequences

- The key never enters a bot's Machine or the daemon. A bot on mvmd
  reaches its model only through the gateway, for the models the owner
  allowed, within the owner's limits.
- A bot given a model key on a PC whose mvmd is older than release 12
  reaches nothing through it, and the hub says why at each step.
- A bot whose workspace was made before the key was given runs on the
  owner's login until its workspace is made again (LINK-4).
- The real run on a PC with KVM is the PR's verify-on-pc.

## Rejected

- **The key in the bot's environment, as before.** It is the value in
  the Machine, which #2715 decided against.
- **One copy of a key for every bot.** A take-back would then reach
  every bot; a copy per bot is taken back alone, as an HTTP secret's is.
- **The runtime inside the Machine puts in the gateway's address**, as
  [ADR-0312](./0312-the-default-cluster-manager-binds-a-bots-machine-to-its-organizations-model-key-under-a-token-it-draws-for-that-machine-and-leaves-the-gateway-address-to-the-runtime-inside.md)
  decides for the default cluster. That runtime is not built yet, and a
  PC's daemon can read the address itself (garam-bot ADR 0092); once it
  is, a PC could use it too.

## Signs the decision was wrong

Owners give model keys they cannot name models for, as a key for a
gateway of their own; or the Machine API comes to take a binding
whose placeholder its host draws, and the daemon's draw is then mvmd's.
