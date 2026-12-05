# ADR 0211: The desktop app requires interface 12 0.1 or later, and 0.2 to stop a Bot after its task

> Status: accepted
> Date: 2026-12-05

Supersedes the interface 12 bullet of
[ADR-0202](./0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md)
decision 7, and nothing else of it. Interface 12 is read at garam-bot's
tag `api/v0.16.0`.

## Context

ADR-0202 decision 7 requires a `SpecRelease` whose major and minor
equal 0.1. The daemon serves 0.2.0, which adds a Bot's activity and
stopping after the current task, and the app uses both. VER-3 of the
interface asks a client to report a daemon as unsupported when it
serves no release that has every feature the client relies on, and the
client suite at `api/v0.16.0` requires a 0.1.0 daemon to stay
supported. A 0.1.0 daemon ignores the stop's `mode` and stops at once
(STOP-5).

Rejected: requiring 0.2 of every call, which fails the client suite and
refuses a daemon the app can still list, watch, claim from and delete
at.

## Decision

The app requires interface 12 `v1alpha1` at a `SpecRelease` of 0.1 or
later within major 0. Stopping a Bot after its current task requires
0.2 or later: on an earlier daemon the app reports it as unsupported
and sends no stop.

## Consequences

- A 0.1 daemon is read as holding no activity.
- A stop at once and a start work on a 0.1 daemon.
- Each later feature the app relies on names the release that added it,
  at the call that uses it.

## Signs the decision was wrong

- A person on a 0.1 daemon reads an empty activity as a Bot that has
  done nothing.
- Calls with a release of their own multiply until one base release
  would be simpler to state and to test.
