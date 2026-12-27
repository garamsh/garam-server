# ADR 0463: A parsed policy is kept past its request, and a permission check asks in one batch

> Status: accepted; supersedes in part ADR-0402 (decision 1)
> and ADR-0171 (decision 5)
> Date: 2026-12-28

## Context

Every decision composes all the active policies of an organization, and
each request parsed the text of every guardrail and `permit` again. With
71 such policies that parse was most of what a request cost the service.
A console screen asks the platform some tens of requests, so a few
screens opened together held the service's processor long enough that a
list's batch ran past its time and answered 503.

`checkPermissions` added to it. It asked one `Evaluate` per pair
([ADR-0171](./0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)
decision 5), so each pair composed the policies again, and every screen
sends several checks.

## Decision

1. The service keeps what a stored guardrail or `permit` parsed to,
   past the request that parsed it. An entry is held by the organization
   and the policy's GRN, and answers only for a row whose whole body
   equals the one parsed. Nothing else is kept: which policies are
   active, and their bodies, are read from the database by every request
   as
   [ADR-0402](./0402-a-batch-of-questions-reads-an-organizations-policies-once-and-is-decided-several-at-a-time.md)
   has it, and role links, composed sets and decisions are not kept.
2. What is kept is bounded by 2 MiB of policy text. Past it all are
   dropped and parsed again.
3. `checkPermissions` puts the pairs `Check` alone decides to the
   service in one `Evaluations` request, as probes. A pair a delegation
   grant also decides is asked as it was.

## Consequences

- A write answered before a request is sent is read by it, as before: a
  policy deactivated, deleted or written again is never answered with
  what it parsed to earlier. ADR-0146's condition on a cache added later
  holds.
- Each replica holds more memory: up to about 65 MiB where the text kept
  is at its bound, and about 2 MiB for an organization of some 70
  written policies.
- One organization's writes past the bound make every organization's
  policies be parsed again once.
- The pairs of one batch are decided on entities read at one moment.

## Signs the decision was wrong

- The service's memory grows past what its deployment gives it.
- The bound is dropped often enough that requests parse as much as they
  did.
