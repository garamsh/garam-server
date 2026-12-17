# ADR 0311: A default-cluster Bot whose plan size changed is moved to a machine of the new size once the cluster's memory holds it

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md) and
> [ADR-0326](./0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)
> Date: 2026-12-14

Drafted for #2870. It builds what
[ADR-0283](./0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md)
left under "Not built here": recreating the machine of a Bot whose plan
size changed.

## Context

- **What changes a size.** The connector stamps the plan's CPU, memory
  and disk on each Bot as `bot.garam.sh/machine-cpu`, `-memory` and
  `-disk` (ADR-0283 decision 3), so a plan change reaches the Bot as
  changed annotations. The manager then asks for the machine
  `bot-<uid>` under a spec of another size.
- **What the provider does with it.** Interface 3's LIFE-7 (bot ADR
  0091, #2933) lets a provider replace a workspace's workload under a
  spec whose data volume is the same, and keeps the volume; a disk of
  another size stays `ErrConflict`, and growing one in place is #2935.
  The naru Machine provider replaces nothing: naru's Machine API
  compares the spec it was given and changes no Machine, so every size
  change is `ErrConflict`. Until now the host took that conflict as an
  ordinary error, so the pass failed and was tried again for ever and
  the Bot kept its old machine.
- **What a machine's data volume holds today.** The Bot file, which the
  manager writes again on every pass, the runtime's inbox and its
  status. A Bot's Pod held the same on an `emptyDir`, which no restart
  keeps. The bot's engine and the state it keeps do not run in the
  machine yet (#2868).

## Decision

1. **A Bot whose machine is of another size than its annotations give
   is moved to a machine of the new size.** It keeps its place among
   the machines: it is not queued again and takes no second place of
   the cap.
2. **Only the memory decides when.** The move is made once the memory
   the hosts give the machines (`--machines-memory-bytes`) holds the new
   size beside every other machine. Until then the Bot runs on in the
   machine it has, `Running` is `True`, and its message says the
   machine is of the earlier size and that the new size waits for the
   cluster's memory, with the new memory in MiB. A smaller size always
   fits, so a plan that shrinks is applied on the next pass.
3. **The provider is asked to replace the workload first.** The host
   creates the machine under the new spec. A provider that replaces it
   (LIFE-7) keeps the data volume, and nothing more is done.
4. **A conflict deletes the machine and makes it again.** Where the
   create answers `ErrConflict`, as a naru Machine always does and as
   every provider does for another disk, the host deletes the machine
   with its data volume and creates it under the new spec in the same
   pass, then writes the Bot file and starts the runtime as for any new
   machine. Where the provider still holds the deleted name
   (`ErrDeleting`, LIFE-4), the Bot is `Starting` with "The bot's
   machine is being made again at its plan's new size.", and a later
   pass makes it. If by then another Bot came first in the queue, the
   Bot waits behind it, as any Bot without a machine does (ADR-0283
   decision 5).

## Consequences

- A plan change reaches a running Bot within one pass (15 seconds) where
  the cluster has the memory, and is shown on the Bot where it has not.
- A naru Machine loses its data volume on every size change. Today
  that is the Bot file, the inbox and the status, which the manager and
  the runtime write again, as a Pod's `emptyDir` lost them. Once the
  bot keeps state on the volume (#2868), a size change must carry that
  state across; that is #2938, and until it is built a size change
  loses it.
- A provider that replaces workloads keeps the data for a change of CPU
  or memory alone.

## Declined

- **Deleting the machine and queuing the Bot again.** A plan change
  would cost the Bot its place to Bots that came after it.
- **Keeping the old machine until the Bot stops.** A plan that shrinks
  would hold memory the plan no longer gives, and a plan that grows
  would never reach a Bot that runs without end.
- **A snapshot carried into the new machine.** It keeps the data for a
  change of CPU or memory but not of the disk (SNAP-2 wants the same
  size), holds a second copy of every volume on the hosts, and keeps
  the snapshot's name in the machine's spec for its life. Nothing on
  the volume needs it yet; #2938 decides it with the bot's state.
