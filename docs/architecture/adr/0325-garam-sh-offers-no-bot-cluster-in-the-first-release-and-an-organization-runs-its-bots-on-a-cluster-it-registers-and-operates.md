# ADR 0325: garam.sh offers no bot cluster in the first release, and an organization runs its bots on a cluster it registers and operates

> Status: accepted
> Date: 2026-12-16

Drafted for #2502 and #2996. The decision is sauce's of 2026-12-16,
recorded on #2502. It amends
[ADR-0246](./0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md),
[ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md),
[ADR-0283](./0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md),
[ADR-0310](./0310-a-default-cluster-bot-that-waits-for-a-machine-is-past-its-plans-cap-or-fills-its-disk-says-so-with-a-reason-of-its-own-that-the-platform-keeps-and-the-pages-word.md),
[ADR-0311](./0311-a-default-cluster-bot-whose-plan-size-changed-is-moved-to-a-machine-of-the-new-size-once-the-clusters-memory-holds-it.md),
[ADR-0312](./0312-the-default-cluster-manager-binds-a-bots-machine-to-its-organizations-model-key-under-a-token-it-draws-for-that-machine-and-leaves-the-gateway-address-to-the-runtime-inside.md),
[ADR-0313](./0313-the-default-clusters-connector-claims-each-organizations-namespace-for-the-managers-release-and-the-manager-watches-the-bots-and-claims-of-every-namespace.md)
and
[ADR-0318](./0318-a-default-cluster-bot-moved-to-a-new-size-keeps-its-data-in-a-snapshot-of-its-machine-and-its-disk-only-grows-in-place.md).

## Context

garam.sh was to run a default bot cluster for every organization. Running
other people's bots makes garam the operator of their code, their egress
and their secrets, with the capacity and the abuse handling that needs.
garam is a broker between people, bots and the places bots run.

## Decision

1. **The first release offers no default cluster.** A deployment that
   configures none creates no default-cluster instance, and no screen
   offers one. It may return later.
2. **An organization's bot runs on a cluster the organization registered
   or on a desktop connected to the organization.** With neither, the
   screen says to register a cluster or connect a desktop.
3. **The organization operates its cluster and answers for its
   security.** garam holds no credential of the cluster; the connector
   there pulls, as for every cluster.
4. **What the amended records decide for a bot on mvmd holds on an
   organization's cluster** where it does not speak of garam as the
   operator or of a plan: the sealed keys, the reasons a bot waits or is
   stopped, and growing a disk in place. Plans are
   [ADR-0326](./0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)'s.

## Rejected alternatives

- **Offer it with tight limits.** A limit lowers the cost of abuse and
  leaves garam the operator all the same.

## Consequences

- Trying an organization's bot needs a cluster or a desktop first, so
  the install guide is part of the product (#2996).
- The default cluster's code stays off until what an organization's
  cluster shares with it is settled (#2992).

## Signs the decision was wrong

- Organizations stop at registering a cluster and never run a bot.
