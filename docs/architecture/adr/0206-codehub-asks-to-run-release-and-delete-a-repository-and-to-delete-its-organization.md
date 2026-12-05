# ADR 0206: codehub asks to run, release and delete a repository and to delete its organization

> Status: accepted; built in the policy service and the platform's role
> table
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It adds to the actions of
[ADR-0149](./0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md)
and supersedes nothing. garam is read at
`c261952f4b9359917e3067d518e70a7c52acbc6f`; codehub's side was
reported by its lead and not read here.

## Context

- codehub asks `codehub:repo.run`, which the `Codehub` manifest does
  not declare.
- codehub decided, on codehub#370 and codehub#372, to ask
  `codehub:org.delete` for the deletion of an organization in external
  mode, on an explicit call only, and `codehub:repo.delete` for the
  deletion and the restore of a repository.
- codehub decided, on codehub#382 and in its ADR 0074, to ask
  `codehub:repo.release` for creating, moving and deleting release
  refs.
- codehub asks `repo.run`, `repo.release` and `repo.delete` only of a
  whole repository.
- The codehub caller may ask any `codehub:` action on resources of its
  organization, so the caller table needs no change.

## Decision

| Action | Roles | Resource | Context |
|---|---|---|---|
| `codehub:repo.run` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |
| `codehub:repo.release` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |
| `codehub:repo.delete` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |
| `codehub:org.delete` | owner | `Iam::Org` | none |

1. Running a repository's code takes the power writing it takes, so
   `repo.run` is held by the roles that hold `repo.write`.
2. `repo.release` is held by the same roles. It contains no other
   action and no action contains it, so holding or forbidding
   `repo.write` says nothing of a release ref.
3. `repo.delete` covers the restore: one power removes a repository and
   brings it back.
4. None of the three takes `path`: each is a question of a whole
   repository.
5. `org.delete` is the owner's alone. It is not `iam:org.delete`, which
   deletes the garam organization; the two are in different namespaces
   and neither implies the other.
6. The principals are those of the other `codehub` actions.

## Consequences

- A member runs, releases and deletes nothing until a `permit` says so.
- The role table names `org.delete` in the owner's case, beside the
  rows an owner and an administrator share.

## Alternatives rejected

- **Asking `repo.write` for a run, a release or a deletion.** A policy
  could not then forbid one without forbidding the others.
- **A `path` on `repo.run`.** codehub asks it of no path, and a rule on
  one would never apply.
- **A separate restore action.** codehub asks one action for both.
- **Asking `iam:org.delete`.** The codehub caller asks only `codehub:`
  actions.
- **A third value in the role table's rows for owner-only.** One action
  needs it, and the owner's case already names what only an owner holds.
