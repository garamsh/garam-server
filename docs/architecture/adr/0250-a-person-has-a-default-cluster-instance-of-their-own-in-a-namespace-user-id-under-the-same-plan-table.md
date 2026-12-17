# ADR 0250: A person has a default-cluster instance of their own, in a namespace `user-<id>`, under the same plan table

> Status: superseded by
> [ADR-0323](./0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md);
> the personal plan's numbers are tentative until the owner confirms
> Date: 2026-12-13

Drafted for #2766, part of #2502 and #2481. It follows decision 3 of the
bot ownership decision
([#2481, comment 7653791180](https://github.com/garamsh/garam/issues/2481#issuecomment-7653791180)):
a person may put a personal bot on garam's default bot cluster. It
amends [ADR-0246](./0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md)
and [ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
where they say only organizations have a default instance, and it
leaves their containment and their limits as they are.

## Context

- **What 0246 and 0247 say.** Each organization holds one
  default-cluster instance, applied in the namespace `org-<id>` under a
  plan of the limits file. The wording speaks of organizations alone
  because organizations were the only owner then.
- **What the decision adds.** The owner of a bot is one party, a person
  or an organization. A person's bot may sit on the default cluster, in
  a space of the person's own, under the plan table the organizations
  use, Free by default. The numbers are settings (#2595).
- **What the schema holds.** `installations.org_grn` and
  `instances.org_grn` were `NOT NULL` references to `orgs`, and the
  owner segment of every GRN beneath was the organization's
  identifier.

## Decision

1. **An installation and an instance have one owner, an organization or
   a person.** `org_grn` is nullable and keeps its reference to `orgs`;
   `user_grn` is added, nullable, with a reference to `users`; a check
   requires exactly one (migration 000108). The owner segment of the
   GRNs beneath is the organization's identifier, or `user-<id>` for a
   person. An organization's identifier is sixteen hex digits, so no
   organization's segment can equal a person's. The policy outbox marks
   nothing for a person's installation, instance or bot, since the
   policy service holds organizations' entities and a person's own
   instance is decided by the person.
2. **A person's instance is written on their first placement.** No
   migration gives every user one. The statement that writes it makes
   the installation of `garam-default-cluster` and its one instance
   together and ignores a conflict on the person's installation, so two
   first placements make one pair; an installation left without its
   instance gets one again, and a unique index keeps a person's
   installation to one. The installation's `scope` stays `organization`,
   the column's whole-owner value ("the whole of what owns it"), which
   its check admits and which a person's installation also is; a person
   has no projects to narrow it by. The instance is not metered: bot
   hours (ADR-0237) are an organization's.
3. **One function names the namespace from the owner.**
   `grn.NamespaceOf` answers `org-<id>` for an organization and
   `user-<id>` for the person `grn:root/iam/user/<id>`; the platform
   writes it into the declaration and the connector accepts no other,
   as ADR-0246 decision 3 holds for an organization (a declaration that
   names another is 422 on the platform and a conflict at the connector).
4. **The person places on their own instance through `/me`.**
   `/me/default-cluster/declarations` lists, places, reads and
   tombstones declarations on the signed-in person's instance. The
   route names no person: the session does. The person alone decides,
   so no policy is asked, and what they place is what an organization's
   `iam:bot.place` would place: the same checks of the declared object.
   A read writes nothing: a person with no instance reads an empty list.
5. **A person's limits come from the same plan table.** The limits file
   (ADR-0247 decision 1) gains `personalPlan`, the plan a person holds
   unless `people` names another by their GRN; empty `personalPlan`
   is `defaultPlan`, which is Free in the deployment's file. No number
   is in code, so confirming or changing the personal plan is a file
   change. This is tentative until the owner confirms.
6. **The connector reads the owner of an instance as the platform lists
   it.** The default-cluster instance list (`orgGrn`) names the person
   in `userGrn` for a personal instance, one of the two. The connector
   keys its namespace, quota and annotation on the canonical owner.

## Not decided here

- **A person's own registered cluster.** Placing a personal bot on a
  cluster the person registered needs a person-owned
  `garam-bot-connector` installation, its registration and its keys,
  under routes that name no organization. It is #2771's.
- **The desktop's placement.** The desktop sending a personal bot to the
  default cluster is #2772's.
- **Bot-hour limits for a person.** ADR-0237 counts an organization's
  hours. Whether a person's hours are counted is the owner's, with the
  plan numbers.

## Consequences

- An organization's behaviour is unchanged: its rows keep `org_grn`, its
  namespace is still `org-<id>`, and the plan lookup treats an
  organization as before.
- Code that reads `Installation.Organization` or `Instance.Organization`
  meets the zero GRN for a person's own and must read `Owner()` or
  `User`. The routes under `/orgs` cannot address a person's instance.
- A person deleted takes their installation and instance with them
  (`ON DELETE CASCADE`), and the connector deletes the objects when it
  reads the tombstones the list no longer names.

## Signs the decision was wrong

- A person's instance needs the policy service's decisions, which
  decision 1 gives none.
- The owner decides that a person's bots carry bot-hour limits: then
  decision 2's unmetered instance is reversed.
