# ADR 0212: The desktop packages recommend the daemon's and the connector's packages and do not depend on them

> Status: accepted
> Date: 2026-12-06

Supersedes one sentence of
[ADR-0202](./0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md)
decision 8, that the `.deb` and the `.rpm` depend on the daemon's
package and on garam's connector's package, and nothing else of it.
Task G5 of the local-bot goal, garam#2207.

## Context

Both packages now exist: `garam-bot-daemon`, built in garam-bot, and
`garam-connector`, built in `connector/`. Nothing is publicly
distributed, so each is a local file and no package source holds any of
them. The app also shows the whole account, which needs no bot on the
computer it runs on. A dependency would refuse the app's package where
the other two are not given with it, and would install, for a person
who wants the app alone, a daemon whose account is in the `docker`
group.

## Decision

1. The desktop app's `.deb` and `.rpm` name `garam-bot-daemon` and
   `garam-connector` as `Recommends`, and carry neither.
2. `garam-connector` names `garam-bot-daemon` as `Recommends` too, so
   it installs without it and waits for its socket.

## Consequences

- The app installs alone. A person who wants this computer to run bots
  gives all three files to the package manager, or installs each.
- Nothing refuses an app installed without them: it meets a daemon that
  is not there.
- No version is required of either package, so an old one beside a new
  app is not refused at installation.

## Signs the decision was wrong

- People install the app to run bots on the computer and are left
  without the daemon or the connector.
- A package source holds all three and an install still leaves one out.
