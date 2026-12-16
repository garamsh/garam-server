# ADR 0330: The machine API and the chart setting say bot with no alias

> Status: accepted
> Date: 2026-12-16

Drafted for #2160 and #2161, under #2091. The decision is sauce's on
those issues (2026-12-16), the issue bodies being the spec: no alias
for an old name, because garam has published no release. It changes
decision 5 of
[ADR-0203](./0203-the-agent-to-bot-rename-rewrites-stored-grns-and-keeps-old-names-only-where-another-repository-reads-them.md)
and keeps the rest of that record.

## Contents
- Context
- Decision
- What this does not decide
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **ADR-0203 decision 5 kept deprecated aliases** for the machine API's
  `/agents/…`, `/agent-enrollments`, `/agent-enrollment-approvals` and
  `/operators/{controller}/managed-agents` routes and for the chart's
  `GARAM_AGENT_TOKEN_LIFETIME` and `machine.agentTokenLifetime`, until
  the Operator and the supervisor that read them were deployed on
  aurora.
- **The consumers in this repository move in the same pull request.**
  The desktop's hosted bot enrols on the machine listener, and nothing
  under `bot/` calls a renamed route. The Operator and the supervisor
  deployed on aurora are another repository's and change at aurora's
  next deployment.
- **garam is pre-release**, as
  [ADR-0329](./0329-every-list-of-the-browser-api-pages-by-pagesize-and-an-opaque-pagetoken-naming-its-last-entrys-sort-value-and-id.md)
  decision 1 also rests on: no caller holds a release that a removed
  name breaks.

## Decision

1. **No machine route, body field, schema, operation or token keeps
   an `agent` name, and none has an alias.** The routes are
   `/bots/{bot}/…`, `/bot-enrollments`, `/bot-enrollment-approvals`
   and `/operators/{controller}/managed-bots`; an old route answers
   404. The token an assignee mints for a bot is a bot access token
   (`mintBotAccessToken`, table `bot_access_tokens`).
2. **The chart setting is `machine.botAccessTokenLifetime`,** rendered
   as `GARAM_BOT_ACCESS_TOKEN_LIFETIME`, from chart 0.27.0. The old
   value and variable are not read, and the chart's README says so.
3. **Opaque wire values stay**, as ADR-0203 decision 6 and its errata
   keep them: the token prefixes `garam_at_` and `garam_st_`, the
   `Garam-Execution` header, and the contract strings
   `agent-enrollment.v1`, `agent-execution.v1`, `agent-execution.v2`
   and `agent-cutover.v1`. So does the adapter's contract with the
   runtime and the control service it calls, which another repository
   serves: the outbox entry's `agent_id`, the runtime's
   `/agents/{agent}/…` routes, the control service's
   `/v1/agents/{grn}/…` routes and the adapter's `GARAM_ADAPTER_AGENT`
   setting.
4. **A deployment moves server and Operator together.** Neither
   serves the other's old names, so the platform and the Operator that
   calls `/bots/…` go out in one deployment window: the server first,
   because its migration renames the tables the routes read, then the
   Operator straight after. Between the two, the old Operator's calls
   answer 404. A cluster or PC registered before the change registers
   again: what it was given at registration, an enrollment address
   under `/agent-enrollments` among it, names routes that no longer
   answer.

## What this does not decide

- The console's own routes, components and words, which #2460 builds
  anew (#2162 was closed for it).
- The adapter's contract in decision 3, which changes only with the
  repository that serves the runtime and the control service.

## Rejected alternatives

- **The aliases of ADR-0203 decision 5.** They exist for a caller that
  holds a release, and none does; each alias is a second route to
  keep, test and later remove.
- **Renaming the contract strings and the adapter's contract.** Their
  readers are another repository's, which would stop matching with no
  gain to either side.

## Consequences

- `platform/api/machine.yaml`, `lib/platform-sdk-go/machine`, the
  `machineapi` handlers, the desktop's enrolment and the chart move in
  one pull request, with the browser API (#2160) and the tables
  (#2159).
- aurora registers its cluster and its PCs again at the deployment
  that carries this change.

## Signs the decision was wrong

- A caller outside this repository still sends an old route after
  aurora's next deployment.
- A later change needs an alias to roll out, which would mean a
  release was published before the rename finished.
