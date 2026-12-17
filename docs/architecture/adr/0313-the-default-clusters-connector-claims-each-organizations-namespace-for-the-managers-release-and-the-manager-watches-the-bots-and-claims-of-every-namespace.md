# ADR 0313: The default cluster's connector claims each organization's namespace for the manager's release, and the manager watches the Bots and claims of every namespace

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)
> Date: 2026-12-14

Drafted for #2871. It builds what
[ADR-0283](./0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md)
left under "Not built here": watching the organization namespaces made
after the chart is installed. For the default cluster alone it sets
aside garam-bot operator ADR 0091 decision 1 (the chart's runtime rights
are Roles in named namespaces, and no ClusterRole).

## Context

- **Who makes an organization's namespace.** The default cluster's
  connector, `connector/cmd/default`, makes `org-<organization id>` on
  the organization's first declaration and keeps its quota there
  (ADR-0246 decision 5, ADR-0247 decision 1). It runs for every
  organization, so a namespace appears whenever one starts using the
  default cluster.
- **What the manager watched.** The connector chart takes the watched
  namespaces as a value, renders a Role and a claim (a Lease
  `garam-connector-claim` naming `<release-namespace>/<release-name>`,
  interface 4 CLAIM-1) in each, and gives the manager
  `--watch-namespaces` with them, so its cache holds those namespaces
  alone (operator ADR 0091 decision 1). The manager hosts a Bot only
  where its namespace's claim names its release (CLAIM-2), and a claim
  written later wakes that namespace's Bots. A namespace made after
  install was neither cached nor claimed, so its Bots waited for a new
  release of the chart and a restart of the manager.
- **What the machine-hosting mode reads.** Hosting a Bot in a Machine
  (ADR-0283) reads the Bots, their status and the claims, and builds
  nothing in the namespace: no StatefulSet, ServiceAccount, ConfigMap or
  Pod.

## Decision

1. **The default cluster's connector claims each namespace it makes.**
   After making the namespace and before its quota and any object, it
   makes the claim, holder `GARAM_CONNECTOR_MANAGER_RELEASE`
   (`<release-namespace>/<release-name>` of the chart whose manager
   hosts the default cluster's Bots, required). A claim naming that
   release is kept as it is; one naming another release is never
   changed, and the declaration is `conflict`, as a namespace another
   organization holds is. It writes the claim as the installer of the
   organization's namespace (CLAIM-1's "whatever installs"); it is not
   a release of the chart and acts under no claim, so CLAIM-2, which
   binds a release acting under its claim, does not apply to it. Its
   own scope stays the namespace's `garam.sh/organization` annotation.
2. **The chart has an organization-namespaces mode for the manager.**
   `manager.machines.organizationNamespaces=true` gives the manager no
   `--watch-namespaces`, so its cache holds every namespace, and renders
   one ClusterRole bound to the manager: `get`, `list` and `watch` on
   Bots, `update` on `bots/status`, and `get`, `list` and `watch` on
   Leases named `garam-connector-claim`. It renders no watched Role and
   no claim, and refuses `watchNamespaces` and the chart's connector
   beside it, since the default cluster's own connector applies and
   claims. It needs `manager.machines.enabled`.
3. **In machine-hosting mode the manager watches the Bots and the
   claims alone.** The Bot controller drops its watches of what a Pod
   needs (StatefulSets, ServiceAccounts, ConfigMaps, Pods, the trust
   bundle and garam's root) where `--machines-url` is set, so the
   ClusterRole above is every right its cache uses. Where Bots run as
   Pods the controller is unchanged.

## Consequences

- An organization's first declaration makes its namespace, claims it,
  and the claim wakes the namespace's Bots in the manager, with no
  restart and no change to the chart's values.
- The default cluster's manager can read every Bot and claim of the
  cluster. It hosts only the Bots of namespaces claimed for its release,
  and writes nothing but a Bot's status, so a namespace another release
  claims is still left alone.
- The default cluster's connector needs, besides its rights on the
  declared kinds, namespaces and quotas, `get` and `create` on Leases in
  each organization's namespace. The deployment that runs it grants
  them and sets `GARAM_CONNECTOR_MANAGER_RELEASE`; the connector refuses
  to start without it.
- A namespace claimed by the chart before this mode keeps its claim:
  the connector finds it naming the same release and changes nothing.

## Declined

- **Selecting the namespaces by the organization annotation in the
  manager.** It needs a second rule beside CLAIM-2 for which namespaces
  the manager acts in, and a right to read every Namespace; the claim
  already says it, and the manager already acts on it.
- **A cache that adds namespaces as they appear.** The manager would
  still need a cluster-wide right to learn of a new namespace, and the
  cache would restart its informers on each one.
- **Keeping the ClusterRole outside the chart.** The chart would render
  a manager that cannot run without a grant it does not show, and its
  render test could not check the grant is this narrow.
- **Rendering the claim from the chart on a namespace list.** It is
  the install-time list this ADR removes.
