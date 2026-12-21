# ADR 0376: codehub asks to propose to a repository, and it is held as release is

> Status: accepted; built in the policy service and the platform's role
> table
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It adds to the actions of
[ADR-0149](./0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md)
and
[ADR-0206](./0206-codehub-asks-to-run-release-and-delete-a-repository-and-to-delete-its-organization.md)
and supersedes nothing. codehub's side is read in the description of
codehub#464, not in its source.

## Context

- codehub added a `propose` action with proposal refs (codehub#464, its
  ADR 0105, decided in codehub#437). Under an outside decision point it
  asks `codehub:repo.propose`, which the `Codehub` manifest does not
  declare, so the policy service answers an error.
- codehub grants `propose` for a whole repository only, and no other
  action includes it: `write` does not include `propose`.

## Decision

| Action | Roles | Resource | Context |
|---|---|---|---|
| `codehub:repo.propose` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |

1. `repo.propose` is held by the roles that hold `repo.release`. It
   contains no other action and no action contains it, so holding or
   forbidding `repo.write` says nothing of a proposal ref.
2. It takes no `path`: it is a question of a whole repository.
3. The principals are those of the other `codehub` actions.

## Consequences

- A member proposes nothing until a `permit` says so.
- A `permit` can give a principal `repo.propose` without `repo.write`.

## Alternatives rejected

- **Holding it by members too.** A member of an organization reads and
  does not write until an owner's `permit` says so (ADR-0149 item 1),
  and a proposal ref is a write to the repository.
- **Asking `repo.write` for a proposal.** A principal could not then be
  let propose without being let change the repository's branches.
