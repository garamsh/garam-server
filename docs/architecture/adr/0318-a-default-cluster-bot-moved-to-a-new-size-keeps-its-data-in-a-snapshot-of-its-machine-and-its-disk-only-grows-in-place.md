# ADR 0318: A default-cluster Bot moved to a new size keeps its data in a snapshot of its machine, and its disk only grows in place

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)
> Date: 2026-12-15

Drafted for #2938. It amends
[ADR-0311](./0311-a-default-cluster-bot-whose-plan-size-changed-is-moved-to-a-machine-of-the-new-size-once-the-clusters-memory-holds-it.md)
decision 4, which deleted a machine with its data volume on every size
change a provider could not make in place. It follows the decision on
#2938 (2026-12-15).

## Context

- **What a machine's data volume holds now.** The bot's engine keeps its
  state on the machine's `/workspace` (#2868), beside the Bot file, the
  inbox and the runtime's status. Losing the volume loses that state.
- **What the providers can do.** Interface 3's LIFE-7 (bot ADR 0091)
  replaces a workspace's workload under a spec whose data volume is the
  same, and LIFE-8 (bot ADR 0094, #2935) grows the volume in place where
  the provider reports `Capabilities.GrowDisk`. The naru Machine provider
  does neither: every change of a machine's spec is `ErrConflict`. It
  does offer snapshots (`Capabilities.Snapshot`): SNAP-1 takes a
  machine's data volume, consistent when the machine is stopped, and
  SNAP-2 makes a new machine's volume from it, at the snapshot's own
  size and no other.
- **What no provider does.** No provider shrinks a data volume and keeps
  its data, and no restore makes a volume smaller than its snapshot.

## Decision

1. **A change of CPU or memory keeps the data.** Where the provider
   replaces the workload (LIFE-7), nothing more is done, as before.
   Where it answers `ErrConflict` and offers snapshots, the host moves
   the Bot over three steps, one or more passes each:
   1. It stops the machine and takes its data volume into the snapshot
      `bot-<uid>-keep`. The Bot is `Starting` with "The bot's machine is
      being moved to its plan's new size, and its data is being kept for
      the new machine." The stopped machine keeps its place among the
      machines: it is not queued and its memory stays held.
   2. Once the snapshot is `SnapshotReady`, and not before, the host
      deletes the machine and creates it under the new spec with
      `FromSnapshot` set to the snapshot, at the snapshot's disk. The
      Bot file is written and the runtime started as for any new
      machine.
   3. Once the machine made from the snapshot runs, the snapshot is
      deleted.

   A snapshot that fails deletes nothing: the machine is started again
   at its earlier size, the snapshot is dropped, and the pass fails, so
   a later pass takes a new one. A snapshot the provider refuses starts
   the machine again in the same way. Where the provider still holds the
   deleted name (`ErrDeleting`, LIFE-4), the snapshot holds the data and
   a later pass makes the machine from it.
2. **A machine made again for another model key keeps its data the same
   way.** A Bot bound to another key than its machine (ADR-0312) moves
   through the same three steps.
3. **A larger disk only grows in place.** Where the provider reports
   `GrowDisk`, the host asks for the larger disk and the provider grows
   the volume (LIFE-8). Where it does not, the machine keeps the disk it
   holds, `Running` stays `True`, and its message says the provider does
   not grow a disk in place and that the plan's disk waits, in MiB.
4. **A smaller disk is never applied.** The machine keeps the disk it
   holds, and its message says why, as the runtime's disk verb measures
   the volume: that the bot's data does not fit in the plan's disk, or
   that it fits but no workspace provider moves a data volume into a
   smaller one and keeps its data. Where the machine does not run, the
   message says the plan's disk waits until the data can be measured.
5. **A provider that neither replaces nor snapshots leaves the Bot in
   its machine.** It runs on at its earlier size, with a message that
   says so. No data volume is deleted to resize a machine.
6. **Sweeping a Bot that is gone deletes its keep snapshot** with its
   machine.

## Consequences

- A plan change no longer loses a default-cluster Bot's state.
- A naru Bot moved to a new size is stopped for the time a snapshot and
  a restore take, and the hosts hold a second copy of its volume until
  the new machine runs.
- The machine made from the snapshot names it in its spec for its life,
  so the host asks for that machine under the same `FromSnapshot` after
  the snapshot is deleted; where a provider answers that as
  `ErrSnapshotNotFound` for the machine it already holds, the host
  leaves the machine as it is.
- Between the delete and the restore a Bot holds no machine, and a Bot
  that came before it in the queue may take the freed place first; its
  data stays in the snapshot until it is admitted. A Bot deleted in that
  window leaves its snapshot behind, as the sweep reads the machines and
  interface 3 lists no snapshots.
- A plan whose disk shrinks is shown and not applied until a provider
  can restore a volume into a smaller one, which needs the Machine API
  to take a restore of another size than its snapshot (SNAP-2).

## Declined

- **Deleting the machine before the snapshot is ready.** A snapshot that
  then fails would lose the data.
- **Snapshotting a running machine.** SNAP-1 makes that crash-consistent
  only; the engine's state is kept whole only with the machine stopped.
- **Growing the disk through a snapshot.** SNAP-2 restores only into a
  volume of the snapshot's own size.
- **Queuing the moving Bot again.** A plan change would cost it its
  place, as ADR-0311 declined.
