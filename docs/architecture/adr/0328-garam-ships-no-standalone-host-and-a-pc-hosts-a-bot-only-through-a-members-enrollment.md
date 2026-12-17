# ADR 0328: garam ships no standalone host, and a PC hosts a bot only through a member's enrollment

> Status: accepted
> Date: 2026-12-16

Drafted for #2588, which #2127 was merged into. The decision is cupa's
of 2026-12-15 on #2588, option (b): remove the standalone host by an
ADR, and keep the enrollment and supervisor credential path that
[ADR-0315](./0315-a-members-acceptance-of-a-bot-request-approves-their-pc-as-its-host-and-leaving-the-organization-revokes-it.md)
uses. It supersedes
[ADR-0085](./0085-a-standalone-supervisor-owns-each-generation-as-three-containers-on-a-rootless-docker-daemon.md),
[ADR-0087](./0087-a-standalone-runtime-revision-names-its-ego-and-instructions-and-the-adapter-has-its-own-way-to-garam.md)
and
[ADR-0089](./0089-a-standalone-agents-memory-moves-only-through-a-verified-copy-its-new-generation-accepts-before-it-activates.md)
in full, and
[ADR-0082](./0082-a-standalone-host-runs-its-agent-under-a-supervisor-an-administrator-approves-by-its-keys.md)
and
[ADR-0111](./0111-a-directly-attached-runtime-is-activated-by-a-one-agent-host-authority-on-the-generation-it-reports-and-its-store-lock.md)
in part, as §Decision names.

## Context

`garam standalone prepare|enroll|run` and `garam copy-memory` ran a
host's agent under a supervisor built into garam's binary
(`platform/internal/workload`). Its runner started a runtime container
as `agent --config /etc/garam/config.yaml --agent-id …`, a command bot
ADR 0040 removed with the sherlock images. No image takes that
contract: `bot-release.yml` publishes `garam-bot run` and a workspace
that reads `GARAM_BOT_*`, so publishing images would not make the
runner work, and `workload-integration` and `standalone-e2e` could not
run. Reviving it is a redesign against garam-bot, not a release task.

Where a bot runs is decided elsewhere. A personal bot runs on its
owner's PC
([ADR-0323](./0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md)),
in an OS sandbox (bot ADR 0099 under
[ADR-0220](./0220-a-bots-work-runs-on-the-host-in-an-os-sandbox-by-default-and-a-container-or-a-microvm-is-a-choice.md)).
An organization's bot runs on a cluster the organization registers and
operates, on mvmd, and garam.sh offers no default bot cluster
([ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)),
or on a member's PC that hosts it (ADR-0315). That last path spends an
approval on `enrollStandaloneAgent` and holds a supervisor credential,
which is ADR-0082's enrollment without its runner.

## Decision

1. **garam ships no host runner.** `garam standalone` and
   `garam copy-memory` are removed, with `platform/internal/workload`,
   `platform/tests/standalone`, `platform/tests/workload`, the
   `workload-integration` and `standalone-e2e` targets and the
   adapter's `GARAM_ADAPTER_CONTROL_SOCKET`, which only that runner's
   socket used. ADR-0085, ADR-0087 and ADR-0089 are superseded in
   full.
2. **The enrollment and the supervisor's credential stay.**
   ADR-0082's approval by a bootstrap secret's hash, its spending on
   `enrollStandaloneAgent` under `standalone-enrollment.v2`, the
   supervisor registration and its credential exchange, replacement,
   revocation and the organization's lists are kept, because ADR-0315
   builds on them. What ADR-0082 says of the host preparing and running
   its agent under garam's runner is superseded. The route and contract
   names keep `standalone`, since the desktop calls them by those names.
3. **Direct placement keeps its admission and loses its attach mode.**
   An approval naming `direct` is admitted and fenced as ADR-0111 says,
   and a member's hosting is one. The supervisor's attach mode, which
   read a runtime's status and forwarded its activation, is superseded
   with the runner.
4. **The console offers no host approval of its own.** "Add a PC" and
   "Move to another PC" pasted what `garam standalone prepare` printed,
   which no host prints now, so they are removed. The list of PCs, a
   join request's cancel and a PC's stop stay. The browser-facing
   `approveAgentEnrollment` stays an administrator's route and the
   console does not call it.
5. **The machine routes #2127 named stay for now.** None has a caller
   outside garam: `mintAgentToken`, `activateAgent`, `deactivateAgent`,
   `introspectAgentExecution`, `recoverAgentCredential`,
   `prepareAgentEnrollment`, `admitAgentEnrollment`,
   `introspectController` and `introspectOperationAuthority`. Each is
   part of the Operator's or the common enrollment's contract, which
   this record keeps, so removing them is its own decision.
6. **A host runtime contract, if one is needed again, is designed
   against garam-bot** in a new record, not restored from these.

## Rejected alternatives

- **Publish the runtime and workspace images and run the suites in
  CI.** The images garam-bot publishes take another contract, so this
  is a redesign of the supervisor, and `standalone-e2e` adds a model
  credential and its cost to CI.
- **Defer it.** The dead runner stays on dev and the console keeps a
  flow no host can finish.

## Consequences

- garam's binary holds no container engine client, and `platform`
  drops the Docker and SQLite modules the runner alone used.
- A bot on a PC is the desktop's to run (ADR-0315, bot ADR 0099); garam
  answers its enrollment and its identity and nothing of its runtime.
- An administrator can no longer approve a PC from the console, so a
  bot no member hosts runs only on a cluster.
- The removed code stays in git history.

## Signs the decision was wrong

- An organization needs a server, not a member's PC or a cluster, to
  host one bot, and nothing in the product can do it.
- A caller of a route this record kept turns out to need the runner's
  activation forward, and the Operator cannot serve it.
