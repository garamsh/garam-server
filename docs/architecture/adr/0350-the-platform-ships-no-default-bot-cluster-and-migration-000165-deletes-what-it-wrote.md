# ADR 0350: The platform ships no default bot cluster, and migration 000165 deletes what it wrote

> Status: accepted
> Date: 2026-12-20

The follow-up of garam ADR-0350, which removes the default cluster from
the contract. 0349 is the last on `dev` when this is written, so this
takes 0350.

## Context

- **garam ADR-0325** decided that garam.sh offers no bot cluster, and
  this repository kept the default cluster behind `GARAM_DEFAULT_CLUSTER`,
  off by default.
- **garam ADR-0350** removes `defaultCluster` and the two machine routes
  of the default cluster's operator from `api/openapi.yaml` and
  `api/machine.yaml`, and the module `connector/` with them.
- **The data is still there.** Migration 000106 wrote the app
  `garam-default-cluster`, and an installation and an instance of it in
  every organization that existed; 000107 wrote the table of its
  operator.

## Decision

1. **The code goes.** `platform/internal/app` and `machineapi` hold no
   default-cluster service, `cli` no `default-cluster` command and no
   `GARAM_DEFAULT_CLUSTER` or
   `GARAM_DEFAULT_CLUSTER_DEFINITIONS_RELEASE` setting, `org` writes no
   instance with an organization, and `api` hides no app, installation
   or instance and refuses no change to one.
2. **A cluster's definitions release is read from its report alone**
   (cluster-connection REP-12). The release a deployment set for the
   default cluster is gone with the cluster.
3. **Migration 000165 deletes what the default cluster wrote**: each
   instance of an installation of `garam-default-cluster`, with its
   keys, registration tokens, declarations and reports by the cascades
   the schema holds, then the installations, the app, and the table
   `default_cluster_operator`. The outbox triggers mark each delete for
   the policy feed. Audit rows that name them stay. The way down
   restores the table, empty.
4. **The chart refuses the old values.** A values file that sets
   `defaultCluster` or `api.defaultClusterDefinitionsRelease` stops the
   render and names the value, so a deployment that had the cluster on
   is told rather than left without it.
5. **The console's declare-a-bot form asks the namespace of every
   place**, as it did for a cluster the organization connected.
6. **ADR-0246 is superseded** in what ADR-0325 left of it, and its
   amendments with it.

## Consequences

- A client that read `defaultCluster` reads nothing there; the SDKs
  are generated from garam's contract at the pin that carries ADR-0350.
- `automatic_install` and the fixed policies stay as the mechanism
  `codehub` uses.
- The audit credential kind `instance_registration_token` stays in the
  schema's check for the rows already written; no code writes one.

## Signs the decision was wrong

- garam.sh offers a bot cluster again.

## Options considered

- **Leave the rows and hide them.** The routes already answered them as
  not there while the setting was off; nothing would ever turn it on,
  and the rows would go on holding installations in every organization.
