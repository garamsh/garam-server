# ADR 0326: garam has no plan or limit counted in bot run time

> Status: accepted
> Date: 2026-12-16

Drafted for #2595 and #2997. The decision is sauce's of 2026-12-16,
recorded on #2595. It supersedes
[ADR-0237](./0237-the-default-bot-cluster-counts-an-organizations-bot-hours-at-the-bot-token-exchange-and-stops-it-at-a-limit-the-deployment-configures.md)
and the plan table of
[ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md),
[ADR-0310](./0310-a-default-cluster-bot-that-waits-for-a-machine-is-past-its-plans-cap-or-fills-its-disk-says-so-with-a-reason-of-its-own-that-the-platform-keeps-and-the-pages-word.md)
and
[ADR-0311](./0311-a-default-cluster-bot-whose-plan-size-changed-is-moved-to-a-machine-of-the-new-size-once-the-clusters-memory-holds-it.md).

## Context

The Free, Pro and Team plans limited how long bots run because garam.sh
paid for the machines. Personal bots run on their owner's PC
([ADR-0323](./0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md))
and an organization's bots on its own cluster
([ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)),
so garam pays for no run time.

## Decision

1. **No plan, no count of bot hours, no limit on run time**, and no
   notice, stop reason or request to raise a limit that comes from one.
   #2997 removes them.
2. **Pricing is decided later**, and nothing is kept in the code for it.
3. **What is not a plan stays**: model usage shown to the organization,
   a machine stopped for its egress limit, a full disk, and the order
   limit an organization sets for its own Store.

## Rejected alternatives

- **Keep the count and drop the limit.** A number nobody is charged for
  or stopped by is kept, migrated and explained for no reader.

## Consequences

- The size of a bot's machine is the organization's setting on its own
  cluster, not a plan's.

## Signs the decision was wrong

- The pricing decided later is counted in run time after all.
