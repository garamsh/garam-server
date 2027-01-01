# ADR 0489: the api pod is given 150 seconds after its preStop for the calls of connected services under way

> Status: accepted, built
> Date: 2027-01-01

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It supersedes
[ADR-0408](./0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)
in part: decision 1's grace period, for the api pod alone.

## Context

- A call garam-server makes of a connected service can take up to two
  minutes
  ([ADR-0477](./0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)),
  and a stopping `serve api` drops what has not finished in ten seconds.
- A call cut off after it was handed over stands as `unclear`: nobody can
  tell whether the service did it, and a person who sends it again can
  send it twice. Every rollout would leave some.

## Decision

1. **`serve api`, once it takes no more requests, waits for the calls
   under way**, 125 s at most. Where none is under way it stops as
   before, at once.
2. **The api pod's `terminationGracePeriodSeconds` is `preStopSeconds`
   and 150 s.** Every other workload's stays `preStopSeconds` and 30 s.

## Alternatives rejected

- **A longer shutdown bound for every request.** Anything slow would hold
  a stopping pod, and no other request leaves an outcome nobody knows.
- **Handing the call to another process.** A row handed over is handed
  over once; passing it on needs the same wait to know where it stands.

## Consequences

- A rollout that replaces an api pod with a call under way takes up to
  two minutes longer, and so does an `api.recreate` upgrade's gap.
- A lost Node, or a kill past the grace period, still leaves the call
  `unclear`.
