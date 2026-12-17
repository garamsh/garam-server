# ADR 0323: A personal bot runs only on its owner's PC, and servers and clusters hold an organization's things alone

> Status: accepted
> Date: 2026-12-16

Drafted for #2481 and #2988. The decision is sauce's of 2026-12-16,
recorded on #2481. It supersedes
[ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md),
[ADR-0252](./0252-the-desktop-places-a-personal-bot-on-the-default-cluster-through-the-me-route-and-says-what-a-cluster-cannot-host.md)
and
[ADR-0254](./0254-a-person-registers-a-cluster-of-their-own-as-a-person-owned-connector-installation-and-places-a-personal-bot-on-it.md).

## Context

A personal bot could live in three places: the person's PC, their own
instance of the default cluster, and a cluster they registered. The last
two gave a person an owner role over installations, a namespace
`user-<id>`, a plan and a set of `/me` routes that repeat the
organization's. A bot moved there also lost what makes it personal: the
PC's engine login, its files and its tools stay on the PC.

## Decision

1. **A personal bot runs on its owner's PC and nowhere else.** A bot is
   on one PC; it is not placed on another computer or a cluster.
2. **Only an organization owns an installation, an instance, a cluster
   and a declaration on one.** A person who wants a cluster makes an
   organization.
3. **A personal bot registered with an organization stays on its
   owner's PC.** What ADR-0249, ADR-0251, ADR-0303, ADR-0309 and
   ADR-0315 decide for it is unchanged.
4. **The routes, the namespace `user-<id>` and the rows behind them are
   removed**, not kept for a later return: the platform side by #2988,
   the desktop side by #2989.

## Rejected alternatives

- **Keep a person's own cluster and drop only the default one.** It
  keeps every `/me` route and the second kind of owner for the few
  people who run a cluster, and an organization of one person already
  gives them the same.

## Consequences

- A personal bot stops when its PC is off.
- The owner of an installation is always an organization, so the checks
  that ask which kind of owner it has go away.

## Signs the decision was wrong

- People make an organization of one only to keep a personal bot running
  while their PC is off.
