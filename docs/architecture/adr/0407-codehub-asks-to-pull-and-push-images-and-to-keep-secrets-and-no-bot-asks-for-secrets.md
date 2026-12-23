# ADR 0407: codehub asks to pull and push images and to keep secrets, and no bot asks for secrets

> Status: accepted; built in the policy service and the platform
> Date: 2026-12-23

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It adds to the actions of
[ADR-0149](./0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md),
[ADR-0206](./0206-codehub-asks-to-run-release-and-delete-a-repository-and-to-delete-its-organization.md)
and
[ADR-0376](./0376-codehub-asks-to-propose-to-a-repository-and-it-is-held-as-release-is.md).
It supersedes in part
[ADR-0145](./0145-an-action-is-a-type-and-a-verb-joined-by-a-dot.md)
(item 1, the characters of a verb).

## Context

- codehub asks `codehub:repo.image_pull`, `codehub:repo.image_push` and
  `codehub:repo.secrets`. The `Codehub` manifest declares none of them,
  so the policy service answers an error and pushing an image to
  codehub fails. The two image names are read in
  `crates/adapter-garam/src/authorisation_decision.rs` of codehub at
  `486b288de34a561b8c56663429669fd345993627`; the third is taken
  from the request for this decision.
- Two of the names hold `_`, which ADR-0145 item 1 keeps out of a verb.
- The scope of a bot's token may name any action of the service's
  catalogue (ADR-0362 decision 4, ADR-0372). No service sends the bot
  as the question's actor yet, so a service decides a bot's call as its
  owner's.

## Decision

| Action | Roles | Resource | Context |
|---|---|---|---|
| `codehub:repo.image_pull` | owner, admin, member | `Iam::Org`, `Codehub::Repo` | none |
| `codehub:repo.image_push` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |
| `codehub:repo.secrets` | owner, admin | `Iam::Org`, `Codehub::Repo` | none |

1. `repo.image_pull` is held by the roles that hold `repo.read`, and
   `repo.image_push` by those that hold `repo.write`. No action
   contains another.
2. A verb may hold `_` as well as what a slug holds. A type stays a
   slug.
3. No bot's token carries `codehub:repo.secrets`. The platform keeps
   the actions no bot may ask as one list of names, and both exchanges
   that take a bot's scope read it and refuse a scope that names one.
4. A bot's token may carry `repo.image_pull` and `repo.image_push`.

## Consequences

- A permit naming `repo.write` or `repo.read` says nothing of an image.
- A codehub action added later is listed as one a bot may ask, or added
  to the list of item 3, and a test fails until it is.
- The list holds back what a token carries. A permit that names a bot
  for `repo.secrets` still decides a question whose subject is that
  bot.

## Alternatives rejected

- **Renaming the two actions to `image-pull` and `image-push`.** codehub
  in production already asks the names with `_`.
- **Leaving `repo.secrets` to the policy's two questions.** Until a
  service sends the actor, the owner's side alone is asked.
- **A list of the actions a bot may ask.** Every action of every
  service would be refused to bots until added to it.
