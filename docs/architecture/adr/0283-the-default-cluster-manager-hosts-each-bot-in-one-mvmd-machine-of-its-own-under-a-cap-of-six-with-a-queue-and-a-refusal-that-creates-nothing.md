# ADR 0283: The default cluster's manager hosts each Bot in one mvmd machine of its own, under a cap of six, with a queue and a refusal that creates nothing

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md);
> decision 7's reason superseded by [ADR-0310](./0310-a-default-cluster-bot-that-waits-for-a-machine-is-past-its-plans-cap-or-fills-its-disk-says-so-with-a-reason-of-its-own-that-the-platform-keeps-and-the-pages-word.md) decision 1;
> its Machine part superseded by [bot ADR 0095](../../../bot/docs/architecture/adr/0095-an-organizations-cluster-reaches-mvmd-through-one-agent-sandbox-provider-and-the-machine-resource-and-its-paths-go.md)
> Date: 2026-12-13

Drafted for #2759. It builds what
[ADR-0246](./0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md)
decision 4 and
[ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
decisions 1 and 3 decided and left unbuilt: a Bot of the default cluster
is run in an mvmd Machine, no two Bots share one, and the cluster holds
no more than the cap.

## Context

- **What was decided.** ADR-0246 decision 4: the Machine is made by the
  manager's Workspace controller with the garam Machine API credential,
  one for each applied Bot. ADR-0247 decision 1: the cluster has a cap
  of concurrent machines (6) and a machine size from the plan, with no
  memory overcommit, and a Bot beyond the cap waits in a queue whose
  position the Bot's status shows.
- **What was built.** The connector applies an organization's declared
  Bot to the cluster (`connector/internal/defaultcluster`), and the
  manager (`bot/operator`) reconciles a Bot into a Pod. Nothing made a
  Machine from a Bot, so nothing capped the cluster or queued a Bot.
- **What the interfaces allow.** Interface 1's `Running` and `Available`
  conditions take the reasons of STA-2, among them `WaitingForWorkspace`;
  the platform reads `Available` and shows the reported message as it
  is. Interface 3's `Provider` makes, lists and deletes a workspace and
  writes a file in it; mvmd's exec sessions run a command up to an hour,
  by id, and answer the same session to a repeated start.

## Decision

1. **The manager has a machine-hosting mode, and it replaces the Pod.**
   With `--machines-url` set the Bot controller makes no Pod: for each
   Bot of a claimed namespace it makes one Machine named `bot-<uid>` and
   runs the bot process inside it. Without the flag the controller is
   unchanged. The mode is the default cluster's; a self-hosted cluster
   keeps its Pods.
2. **The credential is the manager's own, one for each Machine.** The
   Machine API calls are made with the garam credential of ADR-0246
   decision 4: a registration token and a caller certificate kept in a
   Secret the chart names and the manager alone may get and update. A
   Machine belongs to one Bot and carries that Bot's file and nothing of
   another's.
3. **The size comes from the organization's plan, stamped by the
   connector.** When the connector applies a Bot it writes the plan's
   CPU, memory and disk to the annotations `bot.garam.sh/machine-cpu`,
   `-memory` and `-disk`, over any value the declaration carried, so an
   organization cannot ask for more than its plan. The manager reads the
   annotations; one it cannot read refuses the Bot (decision 6).
4. **The cap is six machines and memory is never overcommitted.** The
   manager counts the Machines it made and admits a Bot only where the
   count is below `--machines-cap` and the sum of the sizes with the
   Bot's is within `--machines-memory-bytes`. The settings are the
   chart's; no number is in code (ADR-0247 decision 1).
5. **A Bot that does not fit waits in an ordered queue.** The queue is
   every Bot of the cluster without a Machine, ordered by creation
   time, then UID, across organizations. It is derived from the Bots and
   the Machines at each pass and stored nowhere, so a restart of the
   manager loses nothing. Admission stops at the first Bot that does
   not fit, so a smaller Bot behind it does not take its place. A Bot
   larger than all the memory the cluster has holds no place in the
   queue, for it would block every Bot behind it.
6. **A Bot that cannot be hosted is refused, and nothing is created.**
   A Bot the Machine cannot host (an egress the provider cannot enforce,
   a host tool, a size the provider rejects, a size no annotation gives,
   a size larger than the cluster) is reported with reason `Refused` and
   the cause as the message. No Machine and no Pod is made. A provider
   error that is not a refusal (the orchestrator unreachable) is not
   reported as one: the pass fails and is tried again.
7. **Status shows where the Bot is.** A Bot in the queue reports
   `Available=False`, reason `WaitingForWorkspace`, with the message
   "Waiting for a machine: position N of M in the queue", the cap after
   it, and the same message on `Running` with reason `Queued`; a refused
   Bot reports `Running` reason `Refused` with its cause and `Available`
   reason `Failed` with "Refused: " and the cause; a Bot with a Machine
   reports `Starting` until the process runs. The platform already shows the
   message, so its page shows the position with no change to the
   interface.
8. **The bot process runs in a streamed exec session.** After the
   Machine is up the manager writes the Bot's file into it and starts
   `/garam-bot run` as exec session `run-0`; when the session ends it
   starts `run-1`, and so on (at most 64 in a pass), so the process is
   restarted by the manager and a repeated start is idempotent by id.
   A sign-in that needs a long command in the Machine uses the same
   session API.
9. **A Machine whose Bot is gone is deleted.** Each pass lists the
   Machines named `bot-` and deletes those whose Bot's UID is no longer
   in the cluster, so a freed place admits the next Bot of the queue.

## Consequences

- A default-cluster Bot costs one Machine of its plan's size, and the
  cluster runs at most six at once; the seventh waits where its
  organization sees it.
- The queue is a function of the Bots and the Machines, so there is no
  second record to repair after a crash; the price is a list of every
  Bot of the cluster on each pass, which is small at a cap of six.
- The plan reaches the manager through an annotation the connector
  stamps, so the manager reads no plan and no organization's record.
- Interface 1 is unchanged: no release is needed, and the reasons used
  are the ones STA-2 lists.

## Declined

- **A queue stored in a custom resource or a database.** A second
  record that can disagree with the Machines it describes; derived
  state cannot.
- **Letting the platform decide admission.** The platform does not see
  the Machines, and the cap is a limit of the cluster, not of an
  organization.
- **A new condition reason `Queued`.** STA-2's list is closed and the
  platform reads reasons from it; `WaitingForWorkspace` already means
  this.

## Not built here

Tracked as issues linked from the pull request: the bot's own
credentials and connector flags inside the Machine; the cap counting
Machines made by other callers of the same orchestrator; recreating a
Machine whose Bot's plan size changed (a changed size under an existing
name is a conflict today); watching organization namespaces made after
the chart is installed.
