# ADR 0207: Where an app runs is the platform's configuration, read through each installation

> Status: accepted; superseded in part by
> [ADR-0431](./0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md),
> where a deployment is its server and audience alone
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2190.

## Context

- garam-bot's ADR 0054 has garam sign, for a bot, an unbound JWT of a
  codehub deployment's audience. garam must refuse any audience it has
  not registered, so that a bot cannot have it sign a token another
  party trusting garam's issuer would accept.
- #2190 asks for a per-organization record of those deployments: the
  audience and the server URL.
- codehub is a platform app every organization holds an installation of
  (ADR-0192). The platform runs one codehub for all of them, whose URL
  differs between garam deployments, so no migration can write it.
- Alternatives. A new table, or columns on each installation, filled
  from configuration, holds one value once per organization and needs
  something to keep the copies equal as organizations are created and
  the configuration changes. Written per organization by an owner, it
  would let an organization name an audience for garam to sign, which
  is what the refusal exists to prevent.

## Decision

The platform's configuration, `GARAM_APP_DEPLOYMENTS` on
`serve machine`, names by app slug at most one deployment of an app: its
server URL and audience. A deployment is registered in an organization
exactly while the organization holds an installation of that app that is
not revoked. Nothing is stored, and no organization writes it.

## Consequences

- No migration and no copy to keep in step: a changed value applies to
  every organization at the process's next start.
- Revoking one organization's installation also ends its registration.
- No audience may be `policy` or the message issuer, whose tokens garam
  or its policy service accept, and no two apps may share one.
- The lookup is by app slug for any app, so no path branches on codehub.
- An organization cannot register a codehub of its own, and one garam
  deployment names one codehub. Either needs a setting on the
  installation and a decision about who may write it.
- A deployment that configures nothing registers nothing, so every such
  exchange is refused.

## Signs the decision was wrong

- An organization runs its own codehub and asks for its bots to reach
  it.
- Two codehub deployments must be served at once, as during a move from
  one URL or audience to another.
- A route or the console needs to show the deployment to an
  organization and cannot read it from the process that holds it.
