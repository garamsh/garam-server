# ADR 0217: One `garam` package carries the desktop app, the connector and the daemon

> Status: accepted; decision 4 superseded by
> [ADR-0218](./0218-garam-absorbs-garam-bot-under-bot-and-the-daemon-boundary-becomes-a-module-boundary.md)
> Date: 2026-12-08

Introduces the bundle beside the three packages
[ADR-0212](./0212-the-desktop-packages-recommend-the-daemons-and-the-connectors-packages-and-do-not-depend-on-them.md)
governs, superseding none of ADR-0212's decisions: the three packages
stay and its `Recommends` continues to govern them.
Decision 1 of garam#2235, part of the local-bot goal (#2207). The
daemon's package is garam-bot's (its `packaging/nfpm.yaml`,
`packaging/` including `sysusers/` and `tmpfiles/`, merged in
garamsh/garam-bot#1462).

## Context

The local bot is installed from three packages: the desktop app's, the
host connector's and the daemon's, built by three targets in two
repositories. A person runs the package manager three times, edits
`daemon.env`, joins a group and restarts services before the app opens.
ADR-0212 made the app's package *recommend* the
other two so that an app alone installs and a computer with no bot is
not made to carry one. That serves a person who wants the app alone; it
does not serve the first install, which wants the whole PC side at once.

The three packages exist and build: the desktop app's
(`garam-desktop/packaging/`, ADR-0202 §8, ADR-0216), garam's host
connector's (`connector/packaging/`, ADR-0196), and garam-bot's daemon's
(garam-bot's `packaging/`, garam-bot#1462). Each carries a systemd unit,
an env file and, for the connector and the daemon, a `sysusers.d` file.

Nothing is publicly distributed, so each package is a local file and no
package source holds any of them (ADR-0212 §Context). garam-bot
publishes no release artifact for its daemon: `make packages` writes to
`dist/packages/` and uploads nothing (garam-bot
`docs/operations/daemon-linux.md`). What the daemon's package installs
is nevertheless built from source at a commit, and the source of that
build is `github.com/garamsh/garam-bot`, a Go module this repository
already consumes (`garam-desktop/go.mod`, `connector/go.mod`, the `api`
module).

## Decision

1. **One package, `garam`.** A `.deb`, an `.rpm` and an Arch package
   (`.pkg.tar.zst`), built by `make package` at the repository root into
   `packaging/out/dist/`, carry the desktop app, garam's host connector
   and garam-bot's daemon together. It is the artifact a person installs
   on a PC that runs bots.
2. **The three separate packages stay.** `garam-desktop`,
   `garam-connector` and `garam-bot-daemon` are unchanged and remain
   what a headless install uses. ADR-0212's recommendation continues to
   govern them, including the desktop package's `Recommends` and
   `optdepends`.
3. **The bundle carries, and does not recommend or depend on, the other
   three.** It holds their files (the connector's server root among
   them), so a package manager has nothing left to install for them. It
   replaces and conflicts with all three, so installing the bundle
   removes any of them already present and the bundle and one of them
   are alternatives and not a layering. It depends on the system
   libraries and packages the three need (GTK 4, WebKitGTK 6.0,
   libsoup 3, systemd, shadow and the rest) and recommends the engine
   the daemon's workspace runs in, as the daemon's package does.
4. **The daemon's built files come from a pinned module build.** The
   bundle's target fetches `github.com/garamsh/garam-bot` at the version
   `GARAM_BOT_VERSION` pins, builds `cmd/garam-bot`, and takes the
   daemon's packaging files (the unit, `daemon-start`, `daemon.env`, the
   `sysusers.d` and `tmpfiles.d` files, the polkit action and the
   standard WorkspaceClass) from that module's `packaging/`. A release
   artifact is the alternative and is not taken: garam-bot publishes
   none, so there is nothing to pin but the module. Building from the
   module is what the connector's and the desktop's Go dependencies
   already do, and the pin moves as an ordinary change.
5. **One `postinstall` does the union of the three.** It makes the
   accounts and groups (`systemd-sysusers`), the directories under
   `/etc` (`systemd-tmpfiles`), adds `garam-bot` to `docker`, admits the
   connector's account to the daemon, and reloads systemd. It enables
   and starts `garam-bot-daemon.service` and `garam-connector.service`,
   so a first install needs no `systemctl` command from the person
   (garam#2235 decision 3). An upgrade restarts the services as the
   three packages do.
6. **The env files hold overrides only.** The bundle installs the same
   `daemon.env` and `connector.env` the separate packages do, whose
   defaults are the flags and settings a first install needs; a line
   the person edits is kept across an upgrade (`config|noreplace`).

## Consequences

- A fresh Debian or Ubuntu PC installs the PC side with one package
  manager command and opens the app, which is garam#2235's "done means"
  for the install step.
- The bundle is built from three sources at once, so its target is
  heavier than any of the three and its inputs are the desktop's build
  (Go, Node, WebKitGTK), the connector's Go build and the daemon's Go
  module build. It is no part of `make ci`, as the three package
  targets are not.
- The bundle replaces and conflicts with the three separate packages,
  so installing it removes any of them already present on every package
  manager, and they are alternatives rather than a layering.
- ADR-0212's reason for the `Recommends` — an app installed alone must
  not be refused for a missing daemon — still holds for
  `garam-desktop`, which is untouched. It is only the bundle that
  carries the three instead of recommending them.
- The daemon's files in the bundle are the pinned module's, so a
  change to garam-bot's packaging reaches the bundle only when
  `GARAM_BOT_VERSION` moves. Nothing derives the two, so the pin is the
  record of which daemon's packaging a bundle carries.

## Signs the decision was wrong

- The bundle is built and nothing installs it: a person keeps running
  the three package commands.
- A person who wants the app alone installs the bundle and is given a
  daemon whose account is in `docker` and a connector they did not ask
  for.
- The pinned module build drifts from what garam-bot's own package
  installs, so the bundle's daemon and the separate daemon differ in
  the files they write.
