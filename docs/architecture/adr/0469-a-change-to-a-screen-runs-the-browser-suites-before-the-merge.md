# ADR 0469: A change to a screen runs the browser suites before the merge

> Status: superseded by ADR-0488
> Date: 2026-12-28

## Context

ADR 0448 leaves every suite on this repository's images, the browser
suites among them, to the run on `dev`, unless the change is on a
sensitive path or labelled `full-ci`. A change to what a screen draws is
neither, so it merged on its fast gates alone.

The browser suites assert on what the screens draw. A pull request that
changed a screen of the console or the site without the suite reading it
turned `dev` red, and every later pull request is checked merged with
`dev`, so each of them failed for a change it did not hold.

This amends ADR 0448's second decision for the suites of the modules
that draw screens.

## Decision

- **A change to a screen runs the browser suites before the merge.**
  A screen changes where a file of `platform-web` or `site-web` changes,
  other than a unit test or a Markdown file, or where `pnpm-lock.yaml`
  does, which moves the versions the screens are drawn with.
- **Those of the two modules' suites that the change selects run**
  (ADR-0459). Each module's suite reads the other's screens, so a
  change to either runs both.
- **Every other slow check keeps ADR 0448's rule**, and a change to the
  server alone still leaves the browser suites to `dev`.

## Consequences

- A pull request that changes a screen waits for the image builds and
  the browser suites, some minutes longer than for its fast gates.
- A change to the server that moves what a screen shows is still first
  seen on `dev`.

## Signs the decision was wrong

`dev` is still turned red by changes to screens, or mostly by changes to
the server that the browser suites would have caught, or the wait for a
screen change's checks holds up the merges behind it.
