# ADR 0239: The first account of an empty database is made by `garam bootstrap-owner`

> Status: accepted
> Date: 2026-12-12

Drafted for #2101.

## Context

- A user is created by a provider sign-in (Google, Apple) or by
  `/register`, which needs an invitation
  ([ADR-0006](./0006-invitation-tokens.md)), and an invitation
  comes from an administrator of an organization. A database holding no
  user holds no administrator, so the first account was reached only with
  a real provider's credentials or with rows written by hand.
  [ADR-0044](./0044-the-development-only-sign-in-provider-is-removed.md)
  removed the development provider that stood in for this and nothing
  replaced it. garam.sh needs a first account to create its first
  organization (#2481).
- A first-sign-in rule ("the first provider sign-in becomes owner")
  would hand the deployment to whoever reaches the sign-in page first
  after it is installed.
- The password credential
  ([ADR-0041](./0041-a-password-is-garams-own-credential-verified-by-argon2id.md))
  needs no provider and no configuration, so the account can be made
  before any provider is set up.

## Decision

`garam bootstrap-owner --username <name> --org-name <name>` creates a
local account with a password and a new organization the account owns. It
reads the password from the first line of standard input. It runs where
`garam migrate` runs, on the database's own credentials, so what
authorizes it is access to the database and no token. It refuses a
database that already holds a user, checks that under a Postgres advisory
lock so two runs cannot both find it empty, and makes every refusal
before its first write. The lock, the emptiness check and the four
writes (user, credential, organization, owner membership) are one
transaction, so a crash or a dropped connection leaves nothing behind
and cannot lock out the next run. The lock is transaction-scoped
(`pg_advisory_xact_lock`), so it holds behind a transaction-mode
connection pooler too. It serializes bootstrap runs only: a provider
sign-in during one still creates its own user, who owns nothing.

## Consequences

- A fresh deployment has a documented path: migrate, bootstrap the owner,
  sign in with the password, invite everyone else. Every later account
  comes from an invitation or a provider sign-in, as before.
- No sign-in route changes, and no request can create an owner without an
  invitation; the command is not reachable over the network.
- A provider account made later is a different user from the bootstrapped
  one (ADR-0041 keeps the two identifier spaces apart); the owner invites
  it to the organization.
- The command is for the first account only. Recovering a lost owner
  password on a database that holds users is a different decision and is
  not made here.

## Signs the decision was wrong

- Operators run the command against a database that holds users, by
  deleting rows first to get past the refusal.
- A deployment cannot reach a shell with database credentials at all, so
  the command cannot be run where the database lives.
