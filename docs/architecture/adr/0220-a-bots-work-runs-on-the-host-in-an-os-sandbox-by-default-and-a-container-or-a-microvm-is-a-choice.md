# ADR 0220: A bot's work runs on the host in an OS sandbox by default, and a container or a microVM is a choice

> Status: accepted
> Date: 2026-12-11

Drafted for #2402, which reserves 0220.

## Context

- **Where a bot's work runs at a Linux PC today.** The daemon runs
  each Bot's workspace through a provider of interface 3
  ([bot ADR 0034](../../../bot/docs/architecture/adr/0034-the-workspace-provider-is-a-go-driver-interface-that-an-execution-place-links-and-a-naru-machine-is-its-first-production-implementation.md)):
  a container of Docker or Podman, and mvmd where the PC has KVM
  ([bot ADR 0039](../../../bot/docs/architecture/adr/0039-garam-bot-daemon-is-the-connector-of-a-pc-and-a-naru-host-running-several-bots-and-the-pc-app-shows-it.md)).
  Only the container provider is linked; the mvmd provider is not
  (`bot/docs/architecture/bot-system.md` §Goals ④ and ⑤, 5.4).
  sauce's direction of 12-06 (#2262) made Docker the PC's default now
  and a microVM the default once mvmd is ready on a PC.
- **What the container path costs the first release** (#2343, a
  releasable service fast):
  - an image for the bot's work, built, shipped and kept current;
  - the daemon runs in the `docker` group, which can act as root on
    the machine (bot ADR 0039 item 5);
  - the owner's Claude login reaches a workspace only through a folder
    signed in for it and mounted
    ([bot ADR 0056](../../../bot/docs/architecture/adr/0056-a-pc-workspace-gets-the-users-login-from-a-folder-of-its-own-mounted-read-and-write.md),
    bot ADR 0058), and the sign-in itself runs in a container.
- **What running on the host costs.** A host process uses the host's
  tools as they are, with no image, and the login the daemon already
  keeps (bot ADR 0058's store, which only the daemon writes) with no
  folder signed in for a workspace. Left
  unconfined it reaches every file the owner's account reaches, and the
  claude-code adapter runs the harness with `--permission-mode
  bypassPermissions` (`bot/internal/claudeadapter/adapter.go`). Bots on
  the host share its kernel, which isolates them less than a container
  and much less than a microVM.
- **The network.** A container workspace's network is off by default
  and, when the place turns it on, filtered in the container's own
  namespace
  ([bot ADR 0055](../../../bot/docs/architecture/adr/0055-pc-workspace-network-is-opt-in-and-filtered-in-its-namespace.md)).
  That filter is a container's: a holder container with
  `CAP_NET_ADMIN` installs it. A host process has no such namespace of
  its own.
- **Prior art.** sauce's analysis of workspace isolation, kept outside
  this repository, compares Paperclip, whose structure #2402 records as
  the same: running locally is the default, bubblewrap is opt-in, and
  an agent's environment falls back to the instance's default.
- sauce decided on 2026-12-11 (#2402).

## Decision

1. **A bot's work runs on the host inside an OS sandbox by default.**
   On Linux the sandbox is bubblewrap with Landlock:
   - a bot writes only in its own work folder;
   - every other host path is hidden or read-only;
   - its network opens only through a proxy with an allow-list.
2. **Three choices of where a bot's work runs:** the host sandbox, the
   default; a container; and a microVM (mvmd), where the PC has KVM
   and `mvmd -check` passes on it. The microVM choice can be switched
   on and off.
3. **The daemon holds the default, and each bot can override it.**
4. **Host execution without a sandbox is allowed only in an explicit
   developer mode.**
5. **The host sandbox is one more provider of interface 3** (bot ADR
   0034), beside the container, mvmd and naru Machine providers.
6. **The login folder is bound read-only into the host sandbox,** as
   bot ADR 0056 and bot ADR 0058 bind it into a container workspace.

This changes #2262's direction for the PC's default from Docker, and
later a microVM, to the host sandbox. Docker leaves the default path.

Rejected:

- **A container as the default,** as today. It needs an image for the
  first release and keeps the daemon in the `docker` group.
- **A microVM as the default.** The mvmd provider is not linked at a
  PC, and a PC without KVM has no microVM; it stays the choice for the
  kernel isolation the host sandbox lacks.
- **The host without a sandbox as the default.** Every file the
  owner's account reaches would be open to a harness that bypasses its
  permission prompts. It stays only as developer mode.

## Consequences

- The first release runs a bot's work with no image: the host's tools
  as they are, and the daemon's login store bound read-only
  (decision 6), not the owner's own `~/.claude`.
- **What "hidden" covers** (decision 1). The sandbox builds its
  environment and inherits none of the host's, so variables such as
  `SSH_AUTH_SOCK`, `DBUS_SESSION_BUS_ADDRESS`, `DISPLAY` and
  `WAYLAND_DISPLAY` do not reach a bot. The session D-Bus, where the
  OS keyring holds the hub's connector tokens (#2382), the ssh-agent
  socket and the X11 and Wayland sockets are hidden paths like any
  other. Abstract Unix sockets are closed by the sandbox's own network
  namespace, or by Landlock's scoping where the kernel has ABI 6.
- **What the host must allow.** Ubuntu 23.10 and later restrict
  unprivileged user namespaces
  (`kernel.apparmor_restrict_unprivileged_userns`), so bubblewrap
  needs its AppArmor profile there; the package's requirements cover
  it. The microVM asks more of a PC than KVM: mvmd's install guide
  names root supervisors, cgroup v2, Landlock ABI 6, `/dev/net/tun`,
  an fs-verity state directory, IP forwarding, and a VMM, guest kernel
  and initrd the operator places. `mvmd -check` checks them.
- Bots in the host sandbox share the host's kernel. A bot that escapes
  the sandbox reaches what its host process's account reaches. Where
  that matters, the owner picks the microVM.
- Bot ADR 0055's filter stays the container's. The host sandbox's
  network is the allow-list proxy. As bot ADR 0055 says of a proxy,
  what ignores proxy settings reaches nothing; in the sandbox that
  fails closed, since the proxy is its only way out.
- Building it is new work after this ADR merges: the host sandbox
  provider, the daemon's default and the bot's override, and developer
  mode, each its own issue. bot ADR 0052's out-of-process providers
  (#2270) are one route for the host sandbox provider.
- Open issues that assume Docker on the default path are updated when
  this merges: #2235 decisions 3 and 5, #2248, #2259, #2262 items 3, 5
  and 6, and #2304, whose Mac engine ADR meets the open macOS
  mechanism below.
- Still open:
  - the sandbox mechanism on macOS and on Windows;
  - where the proxy's allow-list comes from;
  - where a bot's work runs, as against how it is isolated: this PC, a
    machine reached over SSH, or a remote sandbox such as a naru
    Machine or a provider over interface 3's wire. The same provider
    seam carries it, and decision 3's default and override are not
    meant to cover only the local choices.
- Bot ADR 0034, bot ADR 0039, bot ADR 0055, bot ADR 0056 and
  [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  carry a status line naming this ADR.

## Signs the decision was wrong

- Owners turn on developer mode to get ordinary work done, because the
  sandbox hides paths or the allow-list refuses hosts a bot's work
  needs.
- The PCs the `garam` package installs on refuse what bubblewrap or
  Landlock needs, so most bots run in a container or unsandboxed.
- A bot reaches a file outside its work folder, or a host the
  allow-list does not name, through a path the sandbox did not close.
- Owners who share a PC between bots they do not trust pick the
  microVM so often that it is the default in practice.
