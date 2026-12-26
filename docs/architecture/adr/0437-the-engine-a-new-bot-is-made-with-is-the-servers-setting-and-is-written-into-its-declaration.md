# ADR 0437: The engine a new bot is made with is the server's setting and is written into its declaration

> Status: accepted, built
> Date: 2026-12-27

## Context

A Bot declaration names its engine in `spec.agent.harness`, which the
definitions require. Which engine a new bot starts with was each
client's own choice, so changing it meant releasing every client. garam
ADR-0445 decides that the default is one server setting and that a
declaration naming no engine means `claude-code` for good.

## Decision

1. **One setting.** `GARAM_DEFAULT_BOT_ENGINE`, the chart's
   `api.defaultBotEngine`, names it; unset is `claude-code`. A value that
   is no DNS label stops the process at start. A name the build does not
   know is taken as it stands.
2. **Applied once, on creation.** A new Bot declared with no `harness` is
   stored with the setting's. A later generation is given none, so
   changing the setting changes no bot that exists.
3. **Answered to clients** as `defaultEngine` beside the model routes,
   which the console opens a new bot's form on.

## Rejected alternatives

- **Resolving an absent engine when the declaration is read.** A change
  of the setting would change bots already made.
- **A setting of each client.** They would differ, and each change would
  be a release.

## Consequences

- A console that cannot read the model routes opens the form on
  `claude-code` whatever the setting says.
- An engine no cluster can run is accepted as a default. The bot then
  says it cannot be used, and its engine is changed in its settings.

## Signs the decision was wrong

- An organization needs a default other than the deployment's.
