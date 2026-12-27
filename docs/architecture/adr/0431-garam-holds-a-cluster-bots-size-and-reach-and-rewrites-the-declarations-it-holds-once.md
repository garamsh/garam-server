# ADR 0431: garam holds a cluster bot's size, where its organization lets it go and the service it reaches, and rewrites the declarations it holds once

> Status: accepted; supersedes
> [ADR-0207](./0207-where-an-app-runs-is-the-platforms-configuration-read-through-each-installation.md)
> in part, where a deployment is its server and audience alone;
> superseded in part by
> [ADR-0445](./0445-a-listed-organizations-bot-keeps-the-unlisted-entries-its-declaration-already-held.md)
> (decision 4's refusal of a `listed` bot's declaration that names a
> server on an unlisted host; everything else stands)
> Date: 2026-12-26

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

[garam ADR-0442](https://github.com/garamsh/garam/blob/da2730f631cdd12717892af578e88478db1a4b9b/docs/architecture/adr/0442-a-clusters-administrator-declares-a-model-provider-and-a-trust-policy-garam-declares-bots-and-workspaces-and-a-cluster-bot-reaches-the-internet-but-never-the-clusters-own-network.md)
decides the kinds, the network and the order; this is garam-server's
part.

## Context

- `bot_declarations.object` is the object garam last wrote for a cluster,
  and `bot_declaration_changes` the log a connector reads. Interface 1
  release 0.18.0 has no `template.class`, no `pool`, no `WorkspaceClass`
  and no `BotPool`, and a cluster's API server refuses an object that
  names one.
- A declaration's `permissions.services` is written by the client that
  declares the bot. The exchange compares its name and audience with the
  deployment (`GARAM_APP_DEPLOYMENTS`), not its server.
- A cluster's report says which release of interface 1 it carries.

## Decision

1. **A migration rewrites each live declaration once.** It removes
   `template.class`, `spec.class` and `spec.pool`, raises `generation`
   by one and appends the `apply` to the instance's log, in one
   transaction for every instance and under the rows that order their
   logs. It rewrites the entries the log already holds and takes the
   removed kinds out of it and out of the stored reports, so no
   connector is handed the old shape. It adds no size: a size nobody
   stated keeps the disk the workspace has (garam ADR-0442 decision 13).
   It stops, naming what stops it and writing nothing, on a live
   declaration of a removed kind or with a service that has no `scope`,
   on a declaration to be rewritten whose organization is being deleted,
   and on an instance holding one whose latest report names a release
   below 0.18.0 or none: that connector holds the new shape invalid and
   its bot gets no new token. The one exception is an instance that has
   reported nothing for 30 days, or ever, which serves no bot and is
   rewritten. A constraint then refuses the old shape, so a server of
   the earlier release that still runs stores none. The classes and
   pools taken away are kept in `bot_declarations_before_018`, which a
   later release drops. The down migration puts them back, `standard`
   where a template or a Workspace never had one, and takes `resources`
   and `scope` out, by the same path; the sizes given since are lost.
2. **A Bot takes `resources`, and only a cluster that can read it is
   written to.** Declaring, changing, starting or restarting a Bot, or
   setting its plugins, on an instance whose latest report names a
   release below 0.18.0, or none, is refused 409
   `cluster_update_needed`. The console's bot form asks for no workspace
   class. Size is three optional fields in the bot's settings, each
   showing "the cluster's default" while empty.
3. **The organization's setting is two members of the organization:**
   `botInternet`, `open` (the default) or `listed`, and `botHosts`, at
   most 64 DNS names in the grammar of `permissions.egress`. `PATCH
   /v1/orgs/{org}` takes them under `iam:org.update`, and the change is
   recorded with who made it. The console shows them in the
   organization's settings.
4. **garam overlays the setting as it hands a declaration out.** The
   stored object keeps the hosts the bot's own settings name. With
   `listed`, the object handed out has `permissions.internet: Listed` and
   in `permissions.egress` the bot's own hosts that are also in
   `botHosts`, or all of `botHosts` where the bot names none. With `open`
   it has neither changed. `listed` covers every address a bot reaches:
   the object handed out also keeps only the listed hosts of each screen
   target, and leaves out a tool or service whose `server`, or a tool
   whose federated `tokenURL`, is on a host neither in `botHosts` nor one
   garam's own issuers name, or exactly the host of a deployment in
   `GARAM_APP_DEPLOYMENTS`: the operator wrote that address and the
   organization chose it by installing the app. It is not checked
   against the organization's installations. The stored object keeps
   them, so `open` hands them out again. A declaration of a `listed`
   organization's bot that names such a server is refused 400, naming
   the host. A client that writes `permissions.internet` itself is
   refused 400. A change of either member raises the generation
   of each live Bot declaration of the organization and appends its
   `apply`, in the transaction that changes the organization, so no bot
   keeps the older answer. A change that alters nothing handed out raises
   none.
5. **A deployment gains `scope`, 1 to 32 actions of its app, and garam
   fills a service from it.** A client names a service by `name` alone.
   garam writes `server`, `audience` and `scope` from the deployment of an
   app the organization has installed, and answers 409
   `service_not_installed` where there is none. A client's own value of
   the three that differs is refused 400. The exchange of ADR-0362 also
   refuses a scope outside the deployment's.
6. **A removed kind is left out of a report.** The declared kinds are
   `Bot` and `Workspace`. A connector of an earlier release still
   reports `WorkspaceClass` and `BotPool` objects; they are dropped and
   the rest of the report is kept, and any other undeclared kind is
   refused. A Bot reported with the reason `NotFromGaram` is listed with
   the cluster, marked as not made in garam, with no action but how to
   make it here.

## Consequences

- Bots placed by hand on a connected cluster are seen and not run, and
  the console says so.
- An organization's change of the setting reaches a bot with the
  connector's next answer, and holds for what the bot opens after it.
- Undoing garam-server's release needs its down migration, run before the
  earlier operator is put back.
- Every deployment that names codehub gives its `scope`, or the bots there
  have no codehub.
- No limit on model use or on bots at once is added here.

## Signs the decision was wrong

- An organization needs different hosts for two bots, beyond what one
  list narrowed by each bot can say.
- The generations a setting's change raises are a visible load on a large
  organization's cluster.
- Declarations are refused for a cluster's release often enough that the
  console has to explain it.
