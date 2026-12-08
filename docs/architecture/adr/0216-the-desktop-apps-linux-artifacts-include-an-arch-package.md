# ADR 0216: The desktop app's Linux artifacts include an Arch package

> Status: accepted
> Date: 2026-12-08

Supersedes the artifact list of
[ADR-0202](./0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md)
decision 8, that the artifacts are a `.deb`, an `.rpm` and an
AppImage, and nothing else of it. Drafted for #2246, which reserves no
number.

## Context

ADR-0202 decision 8 named the desktop app's Linux artifacts as a
`.deb`, an `.rpm` and an AppImage. The daemon's package
(garam-bot#1462) and garam's connector's package now build an Arch
package too, from the same Go binary and front end, and Arch has no
`Recommends`, so each names the packages it would recommend as
optdepends. Arch's `pkgver` carries no `-`, which a prerelease needs,
so without an epoch a release and the candidates before it name the
same version and pacman cannot order one after the other.

## Decision

The desktop app's Linux artifacts include an Arch package, a
`.pkg.tar.zst`, built by `make -C garam-desktop package` from the one
Go binary and the built front end, beside the `.deb`, the `.rpm` and
the AppImage. It depends on GTK 4, WebKitGTK 6.0 and libsoup 3, names
the daemon's and the connector's packages as optdepends, and carries
an epoch of 0, so a prerelease orders before the release it precedes.

## Consequences

- An Arch computer installs the app from the package as it does from
  the other two, and updates it from the source it was installed from.
  Where that source is hosted is not decided here.
- Arch has no `Recommends`: the daemon's and the connector's packages
  are optdepends, so a person chooses them and nothing refuses an
  install without them (ADR-0212).
- The `.deb` and the `.rpm` also write epoch 0, which is their
  default, so their ordering is unchanged.

## Signs the decision was wrong

- The Arch package is built and nothing installs it.
- An Arch computer cannot take a release as an upgrade of a candidate
  before it, or the reverse.
