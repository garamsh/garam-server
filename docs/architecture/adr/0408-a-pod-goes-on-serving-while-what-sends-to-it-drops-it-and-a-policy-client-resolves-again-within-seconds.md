# ADR 0408: a pod goes on serving while what sends to it drops it, and a policy client resolves again within seconds

> Status: accepted; built in the chart and the platform; superseded in
> part by ADR-0489 (decision 1's grace period, for the api pod)
> Date: 2026-12-23

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It adds to
[ADR-0178](./0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
(item 5, the rolling update, and §The policy-service client after a lost
Node, item 5, reconnection).

## Context

- During the 0.1.3 rollout, 04:53:25 to 04:53:36 UTC, the two new api
  pods answered 503 17 times (documents, chat, organizations). The calls
  failed as "policy service Evaluate: max retries exhausted", with "no
  route to host", "connection refused" and "connection reset".
- The policy Service is headless and the client balances over the
  addresses DNS answers. grpc-go 1.86 resolves again only when a
  connection is lost, and not within 30 s of the last resolution
  (`MinResolutionInterval`, `internal/resolver/dns/dns_resolver.go`).
- A rollout with `maxSurge: 1` replaces both policy pods seconds apart,
  and a terminating pod closed on SIGTERM.
- `TestDial_NoDecisionFailsWhileThePolicyPodsAreReplaced` puts the two
  together with a DNS server whose answers lag 3 s behind the pods: with
  neither change below, 33 of 91 decision calls failed with "connection
  refused". An api pod new in the same rollout has resolved within the
  last 30 s, so it holds the two old addresses after both are closed.

## Decision

1. **Every workload's container sleeps in preStop**, `preStopSeconds`,
   15, and `terminationGracePeriodSeconds` is that and 30 s. The pod
   leaves the endpoints as it starts to terminate and goes on serving
   until the sleep ends. This covers the policy pods' callers, and the
   routes and Services in front of the api, machine, web and site pods.
2. **The policy client resolves again 5 s after its last resolution at
   the soonest** (`dns.SetMinResolutionInterval`, set once for the
   process). It is shorter than the sleep, so a client that loses one
   old pod learns the new ones while the other old pod still serves.
3. **Decisions stay fail closed, and the retry is unchanged.** A call
   that reaches no pod is an error, and the request is refused.

Each of 1 and 2 is needed: the test fails with the chart's
`preStopSeconds` at 0 (13 of 127 calls) and with the interval at 30 s
(33 of 381).

For the HTTP pods, `TestServeHTTP_NoRequestFailsWhileThePodsAreReplaced`
replaces both behind a route that learns of it 3 s late, through the
`serveHTTP` that `serve api` and `serve machine` stop through: with
`preStopSeconds` at 0, 60 of 118 requests failed, and at 15 none does.

## Alternatives rejected

- **`max_connection_age` on the policy server**, so that clients resolve
  on a period. With 1 and 2 the test loses no call without it, and it
  would close every caller's connection on a timer, the HTTP/1 callers of
  the policy service too.
- **Retrying a decision on another address, or more often.** A client
  whose addresses are all gone has no other address to try.
- **Waiting in the binaries after SIGTERM.** The same wait, written in
  the Go and the Rust server and not available to the console's and the
  site's.

## Consequences

- Each replaced pod takes 15 s longer to stop, and an `api.recreate`
  upgrade is down that much longer.
- The chart needs Kubernetes 1.30 or later for the `sleep` action.
- The upgrade that first installs this replaces pods that have no
  preStop, so it can still fail requests; its new clients resolve again
  within 5 s rather than 30.
- The lags of a real cluster's endpoints, DNS and routes are not
  measured. 15 s is chosen against the test's 3 s lag and 5 s interval.
  The rollout after this one is where the 5xx count is read.
- The console and the site run Next.js, and no test replaces their pods.
  They get the same sleep; what their processes do on SIGTERM after it
  is not measured.
- A connection a caller holds open across the sleep, such as the machine
  listener's kept-alive connections and the live channel, still ends when
  the process stops. No test covers one.
- A lost Node is unchanged: it runs no preStop.
