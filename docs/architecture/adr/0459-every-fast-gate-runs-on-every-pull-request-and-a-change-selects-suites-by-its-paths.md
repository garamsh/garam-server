# ADR 0459: Every fast gate runs on every pull request, and a change selects suites by its paths

> Status: accepted
> Date: 2026-12-28

## Context

`tooling/ci/affected.sh` worked out which modules a change could reach
from the module graph: the `go.mod` and workspace edges, a hand-kept
list of the files one module reads of another, and the documents a test
names. Most of the script and of its test was that graph, and an edge
missing from it left a gate unrun with nothing to show it.

The graph pays for itself where a check is slow. The fast gates are not:
most take about as long as setting up the runner that runs them, and the
short ones already share one job. The suites are what take minutes.

This amends ADR 0448's first decision: before the merge a pull request
runs the fast gate of every module rather than of those its change
reaches.

## Decision

- **Every module's fast gate runs on every pull request** that changes
  anything outside `docs/`. A change to documents alone runs the gates
  of the modules that name one of them.
- **A change selects suites by its paths.** A module's suites run when a
  file of its own changed, a root file or a file in no module changed,
  or a path `tooling/ci/modules` lists beside it changed. A unit test
  file reaches no suite, and a suite's file its own module's.
- **The slow checks keep their rule.** Which suites wait for `dev`, and
  which changes run them before the merge, are as ADR 0448 decides.

## Consequences

- A pull request runs gates it cannot break. It waits for no more jobs
  than before, since the gates that run are grouped as they were.
- No edge between two modules has to be declared for a gate. A suite's
  edges are still kept by hand, and a missing one is first seen on
  `dev`, which runs everything.

## Signs the decision was wrong

The wait for a pull request's checks grows because a gate outside what
the change touches has become the longest job, or a module's gate grows
slow enough that running it on unrelated changes is what holds runners.
