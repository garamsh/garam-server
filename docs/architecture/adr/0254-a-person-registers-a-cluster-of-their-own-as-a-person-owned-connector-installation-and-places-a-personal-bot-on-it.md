# ADR 0254: A person registers a cluster of their own as a person-owned connector installation and places a personal bot on it

> Status: superseded by
> [ADR-0323](./0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md)
> Date: 2026-12-13

Drafted for #2771, part of #2766, #2502 and #2481. It builds on
[ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md),
which left a person's own registered cluster to this one, and on
decision 3 of the bot ownership decision
([#2481, comment 7653791180](https://github.com/garamsh/garam/issues/2481#issuecomment-7653791180)):
a person may put a personal bot on a cluster they registered, and a bot
there follows the registration rules of
[ADR-0249](./0249-a-personal-bot-is-registered-with-an-organization-the-way-a-person-joins-it-and-its-owner-can-end-the-registration.md).
The number 0254 is the next free one on `dev` and in the open pull
requests.

## Context

- **What an organization's cluster is.** An instance of the
  organization's installation of `garam-bot-connector`
  (ADR-0192), whose creation, registration token, keys and
  declarations are routes under `/orgs/{org}`, each authorized as an
  action of the organization's policy.
- **What a person's rows already are.** ADR-0250 made `installations`
  and `instances` owned by an organization or a person (`user_grn`), and
  named the GRNs beneath a person `grn:user-<id>/iam/...`. Only the
  default-cluster pair is written for a person so far. Migration 000108
  allows one instance per person installation, which is the default
  cluster's rule and not a registered cluster's.
- **What does not change.** The registration, the key exchange and the
  connector's reads are keyed on the instance's GRN alone: a token
  resolves to an instance, and the declarations route of the cluster
  connection answers what is placed on that GRN. Nothing there reads
  an organization.

## Decision

1. **A person's cluster is a person-owned installation of an app and
   its instances.** The person installs `garam-bot-connector` for
   themselves under `grn:user-<id>/iam/installation/garam-bot-connector`
   and creates instances of it under `grn:user-<id>/iam/instance/<id>`,
   each answering a one-time registration token as an organization's
   does. A person holds one installation of an app at most, and as many
   instances of it as the app's instance setting admits. The default
   cluster keeps its one instance: migration 000113 narrows the unique
   index of 000108 to its installation.
2. **The person decides, so no policy is asked.** The routes under
   `/me/installations` name no person: the session does, and every GRN
   is derived from it, so another person's installation is a 404. The
   policy service holds organizations' entities (ADR-0250 decision 1),
   so a person may install only a public app that requests no action;
   installing writes a `permit` for each requested action, and there
   is no entity to write it on. An app that requests one is 409, a
   private or retiring app 404, the platform's own apps 403. Uninstalling
   a person's installation purges no policy, and an app's withdrawal
   of actions skips it.
3. **The default cluster is read, not changed, through these routes.**
   Its installation and instance are listed and read like any other,
   and creating or deleting an instance, reissuing a token or
   uninstalling it is 403, as for an organization (ADR-0246 decision
   2).
4. **A declaration is placed on the person's instance as the person's
   own.** The routes list, place, read, replace and tombstone
   declarations as `/orgs/.../declarations` do, with the same checks
   of the object. The person's cluster is theirs whole, so the object
   may name any namespace, as an organization's registered cluster
   does; only the platform's default cluster fixes one (ADR-0246
   decision 3, ADR-0250 decision 3), and a placement on a person's
   default instance through these routes is held to `user-<id>` as it is
   through `/me/default-cluster/declarations`. The installation must
   host bots: its app asks to (`requestsBotHosting`), which is all
   hosting is for a person's installation, as no permit holds it. A
   namespace `org-<x>` or `user-<id>` named there is a label of a
   placement on this cluster and nothing more: it grants no access to
   that organization or person, and the placement is listed under this
   instance alone.
5. **A bot placed there is the person's.** Its owner is the owner of
   the instance it is placed on, and no route here gives an
   organization ownership of it. Registering it with an organization is
   ADR-0249's, built beside the registered-bot model (#2501), and
   ends by the owner without the bot or its memory leaving the person.
6. **Isolation is shown and never blocks.** A cluster the person
   registered runs wherever the person put its connector. The routes
   place on it whatever its isolation, as decision 6 of
   [#2481, comment 7654545498](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
   holds for any host; showing it to an organization is the bot's
   status (ADR-0253, #2779).
7. **The API names the owner of a record in both fields.** `Installation`
   and `Instance` carry `orgGrn` (empty for a person's) and `userGrn`
   (absent for an organization's).

## Not decided here

- **Registering a cluster from the desktop.** The desktop places a bot
  on the default cluster (ADR-0252) and on a cluster the person
  registered, chosen on the bot's screen, through the routes this ADR
  gives. Installing the connector and making the instance, which
  answers its registration token, stay with the API and the CLI.
- **Key listing and revocation, and an instance's update.** An
  organization's routes list and revoke an instance's keys and change
  its name; a person ends a lost key by reissuing the token, which
  withdraws every key the instance held (ADR-0184 decision 7), or by
  deleting the instance. Mirroring the rest is not asked by #2771.
- **Bot-hour limits for a person's cluster.** As ADR-0250 leaves them:
  a person's instance is not metered.

## Consequences

- An organization's behaviour is unchanged. Its installation and its
  instance are named, authorized and written as before.
- `Instance.Owner()` and `Installation.Owner()` name the owner of a
  record, and a consumer reads one of them and not `Organization`.
- No person-scoped policy entity exists, so the lifecycle skips what
  an organization's installation does there: uninstalling a person's
  installation purges no policy entity and withdraws no permit
  (`Uninstall` and `withdrawFrom` in
  `platform/internal/app/lifecycle.go`).
  Deleting an instance or an installation removes its registration
  token, keys, issued tokens and declarations by the foreign keys, as
  for an organization's; `personal_cluster_test.go` in
  `platform/tests/integration` holds it.
- Migration 000113's down direction is lossy: it deletes a person's
  instances beyond the first of each installation, with their keys,
  tokens and declarations, to restore the broader index.
- A person who deletes their account takes their installation and
  instances with them (`ON DELETE CASCADE`), and the connector deletes
  the objects when it reads the tombstones.

## Signs the decision was wrong

- A person's cluster needs an app that requests actions: then a policy
  entity for a person is owed, and decision 2's refusal is lifted.
- People register several installations of one app: decision 1's single
  installation is a limit to drop.
- The default cluster is told from a registered one by its installation
  slug (`garam-default-cluster`) in migration 000113's index and in the
  default instance's `ON CONFLICT` predicate: a second automatic
  personal app, or a renamed slug, needs a column in place of the slug.
