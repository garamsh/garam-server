# ADR 0253: A bot reaches no other principal's workspace by path in any workspace kind, and what the PC cannot close is shown on its status

> Status: accepted
> Date: 2026-12-13

Drafted for #2778, part of #2481. It states the rule of
[#2481, comment 7654545498](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
point 5 for the workspace kinds of [ADR-0220](./0220-a-bots-work-runs-on-the-host-in-an-os-sandbox-by-default-and-a-container-or-a-microvm-is-a-choice.md),
and adds to [ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md),
which keeps one namespace per person: a namespace, a PC or a daemon
shared by several principals gives none of them a path into another's
workspace. It changes nothing ADR-0250 decides.

## Context

- **The rule.** A principal's data is reached through an API that checks
  permission, never by a file path. On one PC or in one namespace,
  knowing another bot's path does not open it.
- **What held.** A mvmd workspace is a microVM given its own folder
  alone. The audit of the other two kinds found, in `bot/`:
  - The container provider mounts two volumes of its own name and, for
    a spec that names them, a read-only socket directory the daemon
    makes for that workspace alone. It mounts no host folder else, but
    it bound a spec's socket directory without asking where it was.
  - The host sandbox mounts its own data, `/tmp` and `/run` and the
    host's system paths, and nothing else of the host. It also binds
    what the operator names with `--sandbox-read-only` and what a spec
    names as a socket directory, and neither was checked: a path that
    held or lay in the state folder showed every workspace's data to
    every other.
  - The host sandbox in developer mode runs with no sandbox, and the
    host's files, other bots' folders included, are open to it.

## Decision

1. **Every workspace kind gives a bot its own workspace and no other
   principal's.** The hub and the daemon mount or allow nothing of
   another bot's folder into a workspace.
2. **A provider refuses what would put another bot's folder in a
   workspace.** The host sandbox's `New` refuses a read-only path that
   is, holds or lies in the state folder, the runtime folder or the
   Claude accounts folder, and its `Create` refuses a spec whose socket
   directory does or is not a clean absolute path. Paths are compared as
   written and as the host resolves them, since a bind follows a link at
   its source. The container provider, where the place names its socket
   root (the daemon always does), binds a socket directory only where it
   is a folder directly in that root and not a link. Without a root it
   binds what its caller names, as interface 3 has it. The refusal is
   `ErrInvalid`, made where the operator or the caller can read it. A
   link swapped in after the check is not caught; the folders are the
   daemon's own, under its own account.
3. **The rule is for principals; the PC's owner is not blocked by it.**
   The owner and their personal bot may enter other bots on their PC
   through the hub's checked paths, and a bot registered in an
   organization reaches only its own workspace
   (#2481, comment 7654670161). That access and its trace are #2781's;
   this decision keeps the path rule it adds to, and gives no path.
4. **What cannot be closed is shown, never refused.** The desktop
   derives, for a bot of a workspace kind on a PC whose daemon says how
   it runs, an isolation value: whether the workspace is a microVM, whether it
   holds its own folder alone, and the gaps that remain:
   - `shared-kernel`: the host sandbox and the container share the
     host's kernel with every other workspace;
   - `developer-mode`: the host sandbox with no sandbox, where the
     host's files are open (the daemon's `developerMode`, PLACE-2);
   - `developer-mode-unknown`: a daemon whose release does not say.

   Its display is #2779's, and no path refuses on any of it
   (#2481, comment 7654545498, point 6).

## Not decided here

- **Showing it.** The bot's status and the organization's list showing
  the value is #2779.
- **The owner's access and its record.** #2781.
- **A cluster's namespaces.** Whether one bot's pod reaches another's
  by the cluster's network or volumes is the cluster's, as ADR-0250
  decides, and is not audited here.

## Consequences

- An operator's `--sandbox-read-only` over the state folder now fails
  the daemon's start with the path and the folder named.
- A daemon of an earlier release is shown with `developer-mode-unknown`,
  not as isolated.

## Signs the decision was wrong

- A workspace kind is added whose mounts take a host path from a spec
  the daemon did not make: decision 2's check then has to be added to
  that provider.
