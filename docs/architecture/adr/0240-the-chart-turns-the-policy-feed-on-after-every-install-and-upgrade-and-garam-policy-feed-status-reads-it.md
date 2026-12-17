# ADR 0240: The chart turns the policy feed on after every install and upgrade, and `garam policy-feed status` reads it

> Status: accepted
> Date: 2026-12-12

Drafted for #2198. The number follows 0239, which #2101 holds.

## Context

- Whether the platform's feed to the policy service runs is a flag in
  garam's own database (`policy_feed.enabled`), off in a fresh one
  ([ADR-0140](./0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md)
  §10), and `garam policy-feed start` turned it on by hand.
- After a database restore on aurora the flag came back off and stayed
  off for 11 days: the policy service held no organization, and every
  console read was denied. No step of an install, an upgrade or a
  restore turned it on, and the only way to read it was SQL.
- `start` locks the source tables against writes while it runs, so a
  deployment cannot run it on every upgrade merely to be sure.
- A serving process may not switch the feed (ADR-0140 §10), which rules
  out starting it at `serve` startup.

## Decision

`garam policy-feed ensure` starts the feed when it is off and touches
nothing when it is on: it reads the flag first, so it takes no lock and
marks nothing on a feed that runs. The chart runs it as a `post-install`
and `post-upgrade` Job (`templates/policy-feed.yaml`), after the migrate
Job, as the migrate Job's account and with its resources;
`migrate.policyFeed: false` renders none. `garam policy-feed status`
prints whether the feed is on and what the outbox holds, pending and set
aside. `cowork policy-feed` gains the same `ensure` and `status`. `start`
stays, and is safe to run twice: it leaves the feed on and marks every
live entity again, which delivery treats as a change to its own state.

## Consequences

- An install, an upgrade and a restore end with the feed on, with no
  manual step; a restore is an upgrade, and the runbook says so.
- An operator who stopped the feed on purpose has it started again by
  the next upgrade, unless the deployment sets `migrate.policyFeed:
  false`.
- The hook needs the release to be upgraded after a restore; a restore
  without a `helm upgrade` leaves the flag as the backup held it, and
  `status` is how an operator sees that.
- cowork's chart is not in this repository, so cowork's deployment runs
  `cowork policy-feed ensure` where it ran `start`.

## Signs the decision was wrong

- A deployment turns the feed off deliberately and is surprised by the
  next upgrade turning it on.
- A restore that reaches no `helm upgrade` leaves the feed off again.
