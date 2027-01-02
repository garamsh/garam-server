# garam Helm Chart

The description of how garam is deployed: the five workloads it runs,
the ports they answer on, and every configuration value a deployment
supplies.

## Contents
- What this is
- What it renders
- Choosing a release name
- Workload identities
- Values a deployment must supply
- Not set by this chart
- Exposure is the cluster owner's
- What a cluster must provide
- Producing the Secrets for a cluster
- Key material and secrets
- Message signing keys in OpenBao Transit
- The Cowork root key in OpenBao Transit
- The policy service
- Delivering the policy feed
- The identity issuer
- Pinning a version
- What keeps it true
- What the checks are complete over
- What it is not

## What this is

[ADR-0042](../../../docs/architecture/adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)
makes this chart the authoritative description of a garam deployment,
superseding ADR-0020's "images and a contract, not manifests".
`docs/architecture/deployment-contract.md` keeps what no manifest can
carry — what readiness reports, what bounds termination, what is not
established — and no longer restates what is here.

Consuming it is the cluster-owning repository's decision to make, not
garam's to assume. Nothing here is written into `garamsh/gitops`, which
held nothing of this chart when it was read on 2026-08-25.

## What it renders

Seven workloads.
A `ClusterIP` Service stands in front of each one that listens (the
policy service's headless), a PodDisruptionBudget in front of each
Deployment, and a `ServiceAccount` for each workload a deployment names
one for (§Workload identities). Each
workload's file renders all of its own objects:

- `templates/api.yaml` — `serve api`, port 8080, probes and `/metrics`
  on 9090.
- `templates/machine.yaml` — `serve machine`, mTLS on 8443, probes on
  8444, `/metrics` on 9090.
- `templates/policy.yaml` — `policy serve`, gRPC over TLS on 8443,
  probes on 8091 (§The policy service).
- `templates/policy-migrate.yaml` — `policy migrate`, a `pre-install`
  and `pre-upgrade` hook, ordered and kept as `migrate.yaml`'s is. The
  two databases are independent, so neither Job waits on the other.
- `templates/web.yaml` — the Next.js console, port 3000.
- `templates/site.yaml` — the Next.js site, the landing page and the way
  in (ADR-0131), port 3000.
- `templates/policy-feed.yaml` — `policy-feed ensure`, a `post-install`
  and `post-upgrade` hook that turns the platform's feed on when it is
  off (§Delivering the policy feed). It runs as the account `policyFeed.serviceAccount` names and
  with `policyFeed.resources`, and `migrate.policyFeed: false` renders none. The
  Job stops after `migrate.policyFeedDeadlineSeconds` (300) so a hung hook
  fails the upgrade rather than blocking it. The render refuses a
  deadline that is not a positive whole number, naming the value, since
  Kubernetes rejects `activeDeadlineSeconds: 0` only at install.
- `templates/migrate.yaml` — the migration Job, a `pre-install` and
  `pre-upgrade` hook. It stops after `migrate.deadlineSeconds` (1800), as
  does `policy-migrate.yaml`'s. Neither carries a `hook-failed` delete policy: a
  failed run's log is the only place its error exists. A consumer that
  renders with `helm template` receives the Job as an ordinary manifest
  and orders it itself (helm v4.2.4, the version `deploy/charts/Makefile` pins).

`serve api` and `serve machine` answer `/metrics` on 9090 alone, which
each one's Service names `metrics`; `serve api`'s probes are there too,
and `serve machine`'s on 8444. A chart and a server image disagree on
those ports across that change, so the chart and the `garam/server`
image are upgraded together and rolled back together.

Every workload but the two migration Jobs runs two replicas, a value
each (`api.replicas`, `machine.replicas`, `policy.replicas`,
`web.replicas`, `site.replicas`), and the chart renders around that
count what
[ADR-0178](../../../docs/architecture/adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
decides:

- **A PodDisruptionBudget** per workload, `maxUnavailable: 1`. It
  covers a voluntary eviction, a drain, and not the loss of a Node.
  `maxUnavailable` rather than `minAvailable: 1`, so a deployment that
  sets one replica does not have every drain blocked.
- **A spread over Nodes**: `topologySpreadConstraints` of `maxSkew: 1`
  on `kubernetes.io/hostname`, `DoNotSchedule`, selecting the workload's
  own pods. With two Nodes and one lost, the replacement stays Pending
  and the survivor serves; on one Node there is one domain and both
  pods schedule.
- **`RollingUpdate`**, `maxUnavailable: 0` and `maxSurge: 1`, in place
  of `Recreate`, so an upgrade brings a new pod up before an old one
  goes and is a handover and not a gap. Two releases then run together
  for the length of the rollout, which is the version-skew rule of
  ADR-0178 §Version skew during a rollout; the console's and the site's
  skew is unmeasured, and `Recreate` for the console is that ADR's
  fallback. `api.recreate: true` and `machine.recreate: true` render
  `Recreate` for that workload, for an upgrade whose two releases must
  not run together (§The Cowork root key in OpenBao Transit).
- **A preStop sleep** of `preStopSeconds` (15) on every workload's
  container, with `terminationGracePeriodSeconds` 30 s longer, and the
  api's 150 s longer: after its requests end it waits for the calls of
  connected services still under way, up to 125 s, and not at all where
  there are none.
  ([ADR-0408](../../../docs/architecture/adr/0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)).
  A pod being replaced goes on serving while the endpoints, the routes in
  front and the policy clients' DNS answers drop it. It needs Kubernetes
  1.30 or later. `0` renders none, and a rollout then fails requests.
  It adds that long to each replaced pod's stop, and to the gap of an
  `recreate` upgrade.
- **A headless policy Service**, `clusterIP: None` under the same name,
  so DNS answers with every ready policy pod and a caller can balance
  over them. `spec.clusterIP` is immutable, so `helm upgrade` from a
  release that rendered a `ClusterIP` policy Service, one from before
  chart 0.18.0, fails on it. That upgrade needs one step first, run by
  hand and not as a hook: `kubectl delete svc <release>-policy`
  (`garam-policy` for release `garam`), after which the upgrade
  creates the headless Service. Callers resolve the name again at their
  next resolution. A first install, and an upgrade between releases
  that both render the headless Service, need no step.

A deployment owes two things the chart cannot render. **At least two
schedulable Nodes**, or `replicas: 1` on each workload: with fewer, the
second pod of a workload stays Pending under `DoNotSchedule`. And a
**database `max_connections` that fits two of each workload**: the pool
of `serve api` and `serve machine` is at the pgx default (ADR-0178 item
7), the policy service's is 16 connections, each holds its own pool
against each of its replicas, and the figure is the deployment's, not
measured here. Where `api.staffReaders` is set, each `serve api` process
holds up to 4 connections more.

## Choosing a release name

Every object here is named after the release, and the name is a
deployment's to choose. A published console or site image holds no
address of the api Service: the browser's `/api/*` calls are sent to
`web.apiUrl` (`site.apiUrl` for the site), which the process reads when
it starts, so any release name works if that value names the api Service
the release renders — `<release>-garam-api` under the default naming.
Before this was decided the address was fixed when the image was built
and a published image reached only the Service a release named `garam`
renders
([ADR-0056](../../../docs/architecture/adr/0056-a-published-web-image-is-bound-to-the-release-name-garam-and-make-ci-checks-the-binding.md)),
superseded by
[ADR-0150](../../../docs/architecture/adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md).

An image started with no `web.apiUrl` answers every request with a 500,
the probes included, so the readiness probe keeps the pod out of
service; no default address stands in.

## Workload identities

Every workload can run as an account of its own, and **the chart creates
none by default**. `<workload>.serviceAccount.name` is the account it
runs as and `<workload>.serviceAccount.create` renders the object under
that name; both are off until a deployment sets them, so the chart
renders none, one, or nine accounts and the values decide which.
`policy-migrate` and `policy-feed` are the ones whose component label
carries a hyphen a values key does not, so their values sit under
`policyMigrate` and `policyFeed`.

| Workload | Kind | Account name |
|---|---|---|
| `api` | Deployment | `api.serviceAccount.name` |
| `machine` | Deployment | `machine.serviceAccount.name` |
| `migrate` | Job | `migrate.serviceAccount.name` |
| `policy` | Deployment | `policy.serviceAccount.name` |
| `policy-feed` | Job | `policyFeed.serviceAccount.name` |
| `policy-migrate` | Job | `policyMigrate.serviceAccount.name` |
| `site` | Deployment | `site.serviceAccount.name` |
| `web` | Deployment | `web.serviceAccount.name` |

`make -C deploy/charts ci` reads this table and fails when the render
stops matching it (§What keeps it true), so a workload added without an
identity decision fails the check rather than reaching a cluster
unnoticed.

**The name is taken verbatim, and the chart composes none.** A name is
the subject an IAM trust policy in the infrastructure repository is
conditioned on — `garamsh/infra`, as the review on #504 read it on
2026-08-24 — so the two repositories have to hold one name, and a
name this chart composed from the release name would move whenever a
deployment renamed its release. That failure arrives at runtime, in a
credential that stops being issued, and a render under one release name
cannot show it — so `make -C deploy/charts ci` renders under two
([ADR-0043](../../../docs/architecture/adr/0043-a-workloads-account-is-named-by-a-value-and-the-chart-creates-none-by-default.md)).

**Set a name only where a role is bound to it.** An account nothing uses
is a subject the next reader takes for one that was needed; an annotated
one is worse, because the annotation makes a consumer assume a role that
may not exist and fail at runtime rather than at apply.
`make -C deploy/charts ci` fails on an account no workload runs as.

**Annotations are how a cloud role binds to an account**, and each
account takes its own through `<workload>.serviceAccount.annotations`.
The chart carries none: which key binds a role is the deployment's
platform's.

They reach an account this chart creates. Setting them with
`create: false` is refused rather than dropped: the chart renders no
ServiceAccount to carry them, and an annotation silently discarded is a
role that never arrives — a failure that surfaces at runtime, in a
credential that is not issued. Annotate that account where it is
created.

**`create: false` with a name set is the supported pair.** The workload
runs as that account and the chart renders no object, which is what a
deployment whose infrastructure repository owns the account needs — it
keeps the object it made, and adoption is not a rename. The reverse pair
is refused: `create: true` with no name has no name to create under, and
the render fails rather than composing one.

**The migrate Job's account is created in the same hook phase as the
Job**, at a lower weight. A `pre-install` hook runs before the chart's
ordinary resources exist, and the apiserver refuses a pod naming an
account it cannot find; a deployment supplying that one itself has it in
place before the release's first install rather than with it.

### Which workloads need one

`serve machine` is the only one that needs an account today. It reads
the key-encryption key the message signing keys are sealed under, which
an earlier release also sealed each organization's certificate authority
under
([ADR-0016](../../../docs/architecture/adr/0016-ca-key-custody.md),
ADR-0104), and refuses to start without it
(`platform/internal/cli/machine.go`). That key arrives in the Secret
`machine.keyMaterial.secretName` names, which this chart does not
create; whatever populates it grants to a subject, and that subject is
the machine listener's own rather than one every pod in the namespace
presents.

`serve api` needs one when it reads a cloud-held secret of its own —
Google sign-in is the pending case. `web`, `site`, `migrate`,
`policy` and `policy-migrate` read none, so a role bound to an account
for any of them would grant what nothing asks for.

Getting the machine listener's identity wrong fails in the right
direction — the pod does not start, and restoring the identity fixes it.
What is unrepairable is the fix that looks obvious from that failure:
minting a replacement key. A different key opens no authority already
sealed and there is no path from one key to another, so every
organization loses the authority it already has
(`deployment-contract.md` §The key-encryption key cannot be regenerated,
which carries what the only remedy costs).

## Values a deployment must supply

`values.yaml` documents each. These have no default and the render
fails without them:

- `image.server.tag`, `image.web.tag`, `image.site.tag`,
  `image.policy.tag` — the version a deployment runs is
  its own to name. A default would go on naming the release it was
  written against once the next one lands, with nothing in the chart
  changed to say so.
- `database.secretName` — the Secret holding `GARAM_DATABASE_URL`.
- `policy.database.secretName` — the Secret holding the policy
  service's own `POLICY_DATABASE_URL`, read by `policy serve` and
  `policy migrate` alike. The policy service keeps a database of its own
  (ADR-0130), so `database.*` does not reach it.
- `policy.issuerCa.secretName` and `.key` — optional: the Secret and
  key of the CA the issuer's https certificate chains to, when the
  image does not trust it. `policy serve` fetches the issuer's keys
  from its `jwks_uri` (ADR-0138).
- `policy.tls.secretName` — the Secret holding the policy service's
  certificate and key (§The policy service).
- `api.policy.tokenIssuer`, `api.policy.caSecretName` and one of
  `api.policy.signingKey.secretName` or `api.policy.signingKeyFile` —
  the feed is always delivered, so what
  it needs is always required (§Delivering the policy feed).
  `api.policy.tokenIssuer` is also what `policy serve` trusts as
  `POLICY_TOKEN_ISSUER`: one value renders both sides, so they cannot
  disagree.
- `api.transit.address`, `api.transit.caSecretName` and
  `api.transit.authRole` — the OpenBao whose Transit key wraps the
  Cowork's space keys, and the role garam logs in to it as with the api
  pod's service account (§The Cowork root key in OpenBao Transit). A
  page is always sealed, so there is no default that does without it.
- `machine.transit.address`, `machine.transit.caSecretName` and one of
  `machine.transit.identityFile`, with `machine.transit.authRole`, or
  `machine.transit.tokenFile` — the same OpenBao for the machine
  listener, which seals what is written to a bot (§The Cowork root key
  in OpenBao Transit).
- `machine.policy.signingKey.secretName` or
  `machine.policy.signingKeyFile` — the Secret the machine container's
  token signing key is copied from, or where in the container it is
  read from when the deployment writes it. The listener asks the policy service
  to decide every send
  ([ADR-0168](../../../docs/architecture/adr/0168-the-machine-listeners-send-is-the-policy-services-decision-consent-included.md)),
  so it renders the `api.policy` address, issuer and root and refuses
  to start without this path (§Delivering the policy feed).
- `machine.keyMaterial.secretName` — the Secret each of the machine
  listener's four key-material files is read from, less whichever of
  them names a Secret of its own (§Key material and secrets).
- `machine.issuer` — the issuer every message signature names
  (ADR-0101). It is an identity, compared byte for byte, and need not
  resolve or be reachable: prefer a stable name the deployment owns
  over the cluster's DNS, so that moving or exposing the listener never
  changes it, and keep it for the deployment's life. The dev cluster's
  is `https://machine.dev.garam.sh`. Its spelling is an https URL with a
  lowercase host, no empty port, no path and no trailing slash, and the
  binary refuses any other at startup. A verifier fetches garam's key
  set from its own `keys-url`, which is where it reaches the machine
  listener and not this value, so nothing here asks for the listener
  to be published.
- `web.apiUrl` — the address the web process reaches `serve api` on,
  read at runtime as the `/api/*` target and by every server-side
  render (`platform-web/src/lib/garam.ts`, binding
  `lib/platform-sdk-ts`); §Choosing a release name says what it must
  name.
  Absent at runtime the process starts and every request, the probes
  included, answers 500: `platform-web/src/env.ts` parses at import, and
  the proxy that carries `/api/*` imports it. `site.apiUrl` is the same
  address for the site, on the same terms (`site-web/src/lib/garam.ts`).
- `web.siteUrl` and `site.consoleUrl` — where each app sends a visitor
  to the other: the site sends every address under `/console` to the
  console, and the console names its own origin to the issuer, whose
  web client it is, by `site.consoleUrl` rendered on it as
  `GARAM_CONSOLE_URL` (garam ADR-0340). `web.siteUrl` is rendered on
  the site too, which writes its canonical addresses and `sitemap.xml`
  under it. Both are read when a request
  arrives, so the published images name no deployment's hosts.
- `site.releasesUrl` and `site.signingKeyFingerprint` — where the
  download page reads the release list from (the release storage's
  address, with `index.json` under it) and the package signing key's
  fingerprint it shows (ADR-0231). The fingerprint defaults to the
  public one of the key release packages are signed with (ADR-0322),
  overridden only to sign with another key. Both remain optional:
  unset, the page says it cannot read the release list, or links the
  issue that publishes the fingerprint.
- `site.helpPage` — the help page at `/help` and `/help/ko`, and the
  console's link to it, off by default; the chart sets
  `GARAM_HELP_PAGE` on both web apps from it.
- `api.skillCatalogUrl` — the https address `serve api` reads garam's
  list of public skills from, at start and hourly (garam ADR-0431). It
  defaults to the published list, so the API's pods reach that host; a
  cluster that lets none out sets it empty, and the public skills answer
  503.

**Each app holds a host-only session.** A person signs in on the site,
and the console signs in as the issuer's web client and holds a session
of its own on its host (garam ADR-0340), so the chart sets no cookie
domain and the two hosts need not share a parent.

**Each image carries the account it declares**, as `runAsUser` and
`runAsGroup` under `image.server`, `image.web`, `image.site` and
`image.policy`. The defaults are what the Dockerfiles build — 10001
for the server image and the policy image, 1000 for the web images'
`node` — and a deployment running any under another account moves the
pair there rather than one pair per workload, because three of the seven
workloads run the server image. The machine pod takes the server pair
for its `fsGroup` as well: the copy
its init container makes has to be owned by the UID the container
beside it reads under (§Key material and secrets).

Setting any one `api.google` value makes the rest required — the guard
is on the set, not on `clientId`, so omitting any one of them refuses
the render and names the one missing. garam refuses to start holding one
half of the credential, and a release installed without the other half
is one whose sign-in method is silently absent.

`site.appleTeamId` and `site.androidCertFingerprints` name who signs the
phone app, which the site's two association files state (ADR-0452). The
team's ID is read from a Secret; the certificates' fingerprints are
listed as values. Unset, the site answers 404 for the file.

`api.apple` is guarded the same way: setting any one of `clientId`,
`appClientId`, `redirectUrl` and `privateKey.secretName` makes
`clientId`, `redirectUrl` and `privateKey.secretName` required
(ADR-0235). The first two render as literals, for the reason
`api.google.clientId` does (§What it is not). The one Secret holds the
key's ID under `privateKey.keyIdKey` and the team's under
`privateKey.teamIdKey`, which the api reads as `APPLE_KEY_ID` and
`APPLE_TEAM_ID`, and Apple's `.p8` file: the api pod copies
it as `apple-signin`, the way it copies the policy signing key, into
`/run/garam/apple-signin/<privateKey.key>` installed 0400 as the pod's
own account, and `APPLE_PRIVATE_KEY_FILE` names that copy, since garam
reads a key file only its own account can reach (ADR-0015).

`machine.botAccessTokenLifetime` defaults to the binary's own `1h` and
bounds every bot access token garam mints (ADR-0100): the binary
refuses to start outside twenty minutes and twenty-four hours. The
bot's operator mints the next token once two thirds to three quarters
of the lifetime has passed, so a quarter of it is the margin its
propagation into the bot's Pod has to fit in; a deployment whose
propagation does not fit raises the lifetime rather than refreshing
later. Until chart 0.27.0 the setting was `machine.agentTokenLifetime`
and the variable `GARAM_AGENT_TOKEN_LIFETIME`; neither is read now
(ADR-0330).

garam counts no bot run time (ADR-0326, garam#2997). Until chart
0.28.0 `botUsage.defaultHours` and `botUsage.warnPercent` set
`GARAM_BOT_USAGE_DEFAULT_HOURS` and `GARAM_BOT_USAGE_WARN_PERCENT`;
neither is read now.

`machine.instanceRegistrationLimit` defaults to the binary's own `10`
and bounds the registrations an app's instances, a connected
cluster's connector among them, send from one address a minute,
counted before the registration token is read so a throttled request
spends nothing (ADR-0184, REG-8; ADR-0192). The binary
refuses `0` and anything but a positive whole number, so no deployment
runs without the bound. A deployment that runs garam-bot-operator's
conformance suite against itself raises it for that run, since the
suite registers more than ten times from one address.

`api.trustedProxies` lists the HTTP proxies in front of `serve api`
as addresses and CIDR ranges, and is empty by default
([ADR-0353](../../../docs/architecture/adr/0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)).
It renders `GARAM_API_TRUSTED_PROXIES`. From a listed peer the
rightmost `X-Forwarded-For` address no listed proxy holds is the
client a password sign-up without an invitation and a failed password
sign-in are counted against;
entries left of it are the client's own and are not read. The site
calls the api from its server and carries on the chain the proxy in
front of it wrote, so a deployment lists the range the site and the
console reach the api from, and the proxy in front of the site must
append the client's address. Empty, the peer is the client, and all who
come through the site share one address's bounds per ten minutes: five
sign-ups, and a hundred failed sign-ins, past which every password
sign-in through the site is refused
([ADR-0415](../../../docs/architecture/adr/0415-a-password-is-tried-a-few-times-for-one-username-from-one-client-and-no-client-keeps-another-out.md)).
A deployment that takes sign-ins lists them. It lists only what nobody
else sends from: each address of the list is passed, however many
follow one another.

`api.edgeProxies` lists the addresses of a service in front of those,
such as a CDN, which others send through too, and is empty by default.
It renders `GARAM_API_EDGE_PROXIES`. One of them is passed once: the
address before it in the chain is the client, even where a list holds
it. A range in both lists is the edge's. List them only where the chain
the api receives still holds the edge's address: behind a source NAT or
a tunnel it does not, and the list stays empty.

`machine.trustedProxies` lists the L4 proxies in front of the machine
listener, as addresses and CIDR ranges, and is empty by default
([ADR-0200](../../../docs/architecture/adr/0200-the-machine-listener-reads-a-clients-address-from-a-proxy-protocol-header-only-from-configured-proxies-and-labels-an-exchange-by-the-subject-it-issued-to.md)).
It renders `GARAM_MACHINE_TRUSTED_PROXIES`. A connection from a listed
peer must open with a PROXY protocol header, v1 or v2, and its source
address becomes the client's address for the per-address bounds and
the request log; a connection from any other peer must not send one.
Empty reads no header. A balancer that rewrites the source needs its
PROXY protocol turned on and its addresses listed here, and an HTTP
router in front is still refused (§Exposure is the cluster owner's).
The leaf's names are not a chart value, since the chart renders no
certificate: `cluster/key-material.sh --public-name <host>`, repeated
for each name, adds a name beside `--machine-host` to the listener's
certificate (§Producing the Secrets for a cluster).

`machine.tokenUrl` turns on the operator key exchange
([ADR-0102](../../../docs/architecture/adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md))
and is empty by default. It renders `GARAM_MACHINE_TOKEN_URL` on both
`serve api` and `serve machine` from one value, through one helper, so
the key `serve api` issues and the audience `serve machine` compares
cannot disagree. Empty renders the variable on neither: `serve api`
then refuses key issuance with 409 `key_issuance_unconfigured` and
`serve machine` answers the exchange 503. The value is the one URL of
the machine listener's `/oauth/token` that every operator and control
service reaches it by, directly or by TCP passthrough as §Exposure is
the cluster owner's requires. It is kept for the deployment's life,
because a keyed operator names it as its audience byte for byte:
changing it refuses every such operator until each is re-keyed with the
new value. It is not `machine.issuer`, the message issuer. Which name it
is follows from where the callers run. A deployment whose operators and
control services all run in its cluster may use the machine Service's
cluster name; one that expects a caller outside the cluster needs a name
reachable from there, such as a TLS-passthrough route, which
`machine.issuer` may be while this value stays the cluster name. Set,
the render refuses what the binary refuses at startup — anything but an
https URL with a host and no user information, query or fragment — and
names the value. No private key passes through it: an operator's key
stays the owner-only file `deployment-contract.md` §Operator key and
enrollment rollout names.

`defaultCluster` and `api.defaultClusterDefinitionsRelease` are gone: garam
ships no default bot cluster (garam's root ADR-0350, after ADR-0325). A
values file that still sets either is refused at render, naming the
value, so a deployment that had the cluster on is told rather than left
without it, and neither `serve api` nor `serve machine` reads
`GARAM_DEFAULT_CLUSTER` any more.

`serve api` is also given `GARAM_MACHINE_ISSUER` from
`machine.issuer` and `GARAM_MACHINE_SERVER_ROOT_FILE`, the root
`machine.keyMaterial` names, projected alone into the api pod as it is
public. It answers the issuer as the machine listener's URL and origin,
and the root, beside every registration token, so the person
registering a cluster hands its connector all of where garam is
(garam#2996). The issuer is the listener's external name, so a
connector outside the deployment's cluster reaches it, which
`machine.tokenUrl` need not be.

The listener also serves the token endpoint under `machine.issuer`
([ADR-0214](../../../docs/architecture/adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)):
an assertion's `aud` may be `machine.tokenUrl`,
`<machine.issuer>/oauth/token` or `machine.issuer`, byte for byte. A
connector's registration answers `<machine.issuer>/oauth/token` where
the two values' hosts, port included, differ, and `machine.tokenUrl`
otherwise. Where they differ, the `machine.issuer` name must route to
the `garam-machine` Service with TLS passed through, be on the
listener's certificate, and be reachable by every connector that
registers, one inside the cluster included.

`policy.resources` reaches the policy pod's `tls` init container as
well as its `policy` container, for the reason `machine.resources`
below gives.

`resources` is empty on every workload. No figure has been measured for
any garam process and setting none is not neutral, both of which
`docs/architecture/deployment-contract.md` §Not established states — so
the chart publishes no figure and the deployment picks its own.

The machine pod is the one with two containers — the `key-material`
init container that performs the copy §Key material and secrets
describes, and the `machine` container beside it — and
`machine.resources` reaches both. One value rather than two, because
what reads a figure reads the pod: a namespace with a quota admits a pod
only when every container carries the resource that quota bounds, and a
QoS class is decided across every container, init containers included. A
second value would leave both of those to a deployment that set only the
one named after the workload. The copy reserves nothing extra either —
a pod's effective request is the max of its init containers and the sum
of the rest, so the same figure on both sides is the figure once.

## Not set by this chart

Every environment variable the source reads is either rendered above or
listed here with the reason. `make -C deploy/charts ci` compares the two
sets against the source and fails on either a name it finds in neither
or a name here that the source no longer reads.

| Variable | Why not |
|---|---|
| `POLICY_TOKEN_ISSUER_FETCH_URL` | A development stack's setting: where the issuer's discovery is fetched when the issuer's name is a browser's address. A cluster's issuer is an https URL the service dials as named. |
| `POLICY_OUTSIDE_SERVICES_FILE` | The registrations of outside services that ask the policy service for decisions (a sandbox executor's node agents, mvmd's, which register with the service `sandbox`; ADR 0348, ADR 0352). A deployment that has none leaves it unset; one that has mounts the file itself, since the registrations name that deployment's organizations. |
| `GARAM_MAIL_SMTP_PASSWORD_FILE` | The SMTP password as a file, for a deployment that writes one (ADR-0359). The chart gives the password from the Secret `api.mail.password` names as `GARAM_MAIL_SMTP_PASSWORD`, and the binary refuses the two set together. |
| `GARAM_GIVEN_WORK_PER_ORG` | How many starts of given work an organization's bots get in an hour (garam ADR-0481 decision 16). The binary's default is the ADR's, 600, and the chart asks no deployment to choose another. |
| `GARAM_GIVEN_WORK_PER_BOT` | Same, for one bot: the default is 60. |
| `GARAM_GIVEN_WORK_PER_ASKER` | Same, between one who asks and one bot: the default is 20. |
| `GARAM_SLACK_CALLS_PER_WORKSPACE` | How many calls from one organization's Slack start a bot in a minute (ADR-0478 decision 15). The binary's default is the ADR's, 60. |
| `GARAM_ADAPTER_AGENT` | The adapter is not one of garam's workloads: it runs beside one agent, in that agent's pod, deployed by whoever runs the agent (`docs/architecture/adapter.md`). |
| `GARAM_ADAPTER_MACHINE_URL` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_GATEWAY_URL` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_TOKEN_FILE` | Same: the adapter's own deployment, whose assignee keeps the token current (ADR-0100). |
| `GARAM_ADAPTER_CONTROL_TOKEN_FILE` | Same: the adapter's own deployment, beside its control settings (ADR-0100). |
| `GARAM_ADAPTER_SERVER_ROOT_FILE` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_CONTROL_URL` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_CONTROL_ROOT_FILE` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_PLACEMENT_TOKEN_FILE` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_OUTBOX_DIR` | Same: the adapter's own deployment. |
| `GARAM_ADAPTER_SIGN_MESSAGES` | Same: the adapter's own deployment, which alone knows whether the runtime beside it accepts a signature (ADR-0101). |
| `GARAM_COWORK_DEV_KEY_FILE` | Development's root key for the Cowork, in the place of OpenBao (ADR-0379). A deployment names `api.transit` and `machine.transit`, and the binary refuses the two set together. |
| `GARAM_MIGRATIONS_DIR` | The migrations ship inside the image and the default resolves to them there. A value here could only point the Job away from them. |

Two things sit outside that comparison:

- `PORT` is not in the table because no garam source reads it. The web
  image sets it (`deploy/local/Dockerfile.web`) and Next.js reads it, so
  the chart sets no value and names 3000 on the container port and both
  probes to match.

## Exposure is the cluster owner's

The chart renders **no Ingress, no Gateway, no LoadBalancer and no
`service.type` value**. Which address each process answers on, and which
of them leaves the cluster, stays the cluster-owning repository's
decision — ADR-0020 settled that and ADR-0042 keeps it. A chart
expresses it by rendering the Services a workload needs to reach another
workload, and nothing that reaches outside.

One rule binds whatever a consumer puts in front of the machine
listener:

- **Nothing that terminates TLS may stand in front of port 8443.** The
  listener terminates TLS itself, under the pair its callers pin
  garam's server root against (ADR-0040). A terminating proxy presents
  a certificate of its own, which no caller pinning that root accepts,
  so every machine call fails. Expose it by TCP passthrough or
  directly, never through an HTTP router that re-originates the
  connection.
- **There is no client CA bundle to mount, and creating one is
  forbidden**, per
  `deployment-contract.md` §What the binary enforces about key material.
  The chart offers no value for one.

The other listeners carry no such constraint: `serve api` and the web
app sit behind an ordinary TLS-terminating proxy — the session cookie's
`Secure` flag assumes one — and the policy service is cluster-internal.

## What a cluster must provide

What this chart asks of a cluster, as obligations an owner can check.
The names are the ones agreed for the aurora cluster
([discussions#6, comment 19779853](https://github.com/garamsh/discussions/discussions/6#discussioncomment-19779853)):
namespace and release `garam`, hosts `garam.garam.sh` (console),
`machine.garam.sh` (machine listener) and `www.garam.garam.sh`
(site). That discussion also records which party provides each item
below; this section records what each item is and how to check it.

| Obligation | Check |
|---|---|
| A PostgreSQL database for garam, its connection string in the Secret `database.secretName` names, under `database.secretKey` (`uri`) | `kubectl -n garam get secret garam-db -o jsonpath='{.data.uri}'` is non-empty, and the Secret is present before the first install: the migration Job is a `pre-install` hook and runs before any ordinary object |
| A second database for the policy service, in the Secret `policy.database.secretName` names, under `policy.database.secretKey` (`uri`). It is a database of its own (ADR-0130) | the same command on `garam-policy-db` |
| TLS passthrough from `machine.garam.sh` to the Service `garam-machine` on 8443. Nothing that terminates TLS may stand in front of it (§Exposure is the cluster owner's) | `openssl s_client -connect machine.garam.sh:<port> -showcerts`, on the port the cluster publishes the passthrough on, presents a certificate that chains to `server-root.pem` from §Producing the Secrets for a cluster |
| An ordinary TLS-terminating route from `garam.garam.sh` to `garam-web` on 3000 (the console proxies `/api/*` to `web.apiUrl`, §Choosing a release name) and from `www.garam.garam.sh` to `garam-site` on 3000 | both hosts answer over https; the chart renders no route (§Exposure is the cluster owner's) |
| Pull of each image a workload runs from the configured OCI registry, through `image.pullSecrets` (`registry-pull`) or a node or account credential | a pod of each workload reaches `Running`; an `ImagePullBackOff` names the registry |
| The Secrets in the table under §Producing the Secrets for a cluster, filled before the first install | `kubectl -n garam get secret` lists each name |
| Kubernetes 1.30 or later, for the preStop sleep (§What it renders) | `kubectl version` reports a server of 1.30 or later |
| At least two schedulable Nodes, and a `max_connections` on each database that fits two replicas of every workload that uses it (§What it renders) | `kubectl get nodes` lists two `Ready` Nodes that the workloads can run on; the database's `SHOW max_connections` is read against the pools |
| A namespace whose PodSecurity level admits `restricted` Pods, which the chart's pods meet (`chart-unittest`, §What keeps it true) | every Pod is admitted |
| Where `liveChannel.trustDomain` is set (garam-server ADR-0347): cert-manager issuing each of `serve api` and `serve machine` an SVID whose one URI SAN is `spiffe://<trustDomain>/ns/<namespace>/sa/<serviceAccount.name>`, into the Secrets `liveChannel.api.svidSecretName` and `liveChannel.machine.svidSecretName` name, and trust-manager publishing the issuing authority to the ConfigMap `liveChannel.bundle.configMapName` names (ADR-0337); pod-to-pod traffic from `garam-api` to `garam-machine` pods on `liveChannel.relayPort` | `openssl x509 -noout -ext subjectAltName` on each Secret's `tls.crt` prints that one URI; a bot workspace's `GET /v1/orgs/{org}/bots/{bot}/workspaces/{workspace}/ports` answers 200 rather than 503 once the cluster's connector holds a channel |
| Where `liveChannel.previewHost` is set (garam root ADR-0343): a wildcard DNS name and certificate for `*.preview.<previewHost>`, and an ordinary TLS-terminating route from it to `garam-api` on 8080 that keeps the `Host` header and lets a WebSocket through | `dig +short 3000-0123456789abcdef0123456789abcdef.preview.<previewHost>` answers the route's address, and `curl -si https://3000-0123456789abcdef0123456789abcdef.preview.<previewHost>/` answers 401 from garam |

The release is installed in the namespace the release names; the
chart renders no Namespace.

## Producing the Secrets for a cluster

The chart creates no Secret and holds no value
(§Key material and secrets). Which Secret each value names, and what it
holds:

| Secret | Key and what it holds | Read by | Produced by |
|---|---|---|---|
| `garam-db` | `uri`: the connection string | `database.secretName` | the cluster's database provider |
| `garam-policy-db` | `uri`: the policy service's connection string | `policy.database.secretName` | the cluster's database provider |
| `garam-machine-key-material` | `ca-kek.hex`: the key-encryption key, 64 hex digits. `tls.crt`, `tls.key`: the machine listener's pair. `server-root.pem`: the root that signed it | `machine.keyMaterial.secretName` | the script below |
| `garam-policy-tls` | `tls.crt`, `tls.key`: the policy service's pair | `policy.tls.secretName` | the script below |
| `garam-policy-ca` | `ca.crt`: the root the callers verify the policy service against | `api.policy.caSecretName` | the script below |
| `garam-policy-signing-key` | `signing.pem`: the RSA private key the api and the machine listener sign their calls to the policy service with | `api.policy.signingKey.secretName` and `machine.policy.signingKey.secretName` | the script below |
| `registry-pull` | the registry credential | `image.pullSecrets` | the cluster's registry credential store |
| `garam-service-keys`, optional | `service-keys.json`: the first-party services' public keys, no secret (§The identity issuer) | `identity.serviceKeys.secretName` | the service that owns the keys |

The Secret names are this section's proposal, as the discussion above
agreed `garam-db`, `garam-policy-db` and the registry pull Secret only; a deployment
that names another sets the value that reads it. The optional Google
sign-in secret and the Transit token and CA are named by their own
values (`api.google`, `api.transit`, `machine.transit`) and produced by
whoever owns those systems. So is Sign in with Apple's key, a Secret
holding the team's `.p8` file under `api.apple.privateKey.key`
(`AuthKey.p8` by default), beside its `key-id` and `team-id`, named by
`api.apple.privateKey.secretName`
and produced by whoever holds the Apple developer account.
The Cowork file store's Secret, named by
`api.coworkFiles.credentials.secretName`, holds the store's access key
under `credentials.accessKeyKey` (`access-key` by default) and its
secret key under `credentials.secretKeyKey` (`secret-key`), produced by
whoever owns the store. The credential is limited to putting, getting,
deleting and listing objects under `api.coworkFiles.prefix` of the
bucket. `api.coworkFiles.endpoint`, `region`, `bucket`, `prefix` and the
Secret are set together or not at all, and the render refuses a part of
them (ADR-0385).
The email domains Secret, named by
`api.emailDomains.credentials.secretName`, holds the mail service's
access key under `credentials.accessKeyKey` (`access-key` by default) and
its secret key under `credentials.secretKeyKey` (`secret-key`), produced
by whoever holds the mail service's account. The credential is allowed
`ses:CreateEmailIdentity`, `ses:TagResource` (garam tags a name as it
makes it, and takes off only a name that has its tag),
`ses:GetEmailIdentity` and `ses:DeleteEmailIdentity`, and nothing else.
Use a mail service account or a region that only this feature uses. Where
the deployment sends its own email from the same account and region, the
credential's policy denies those identities by name.
`api.emailDomains.region` and the Secret are set together or not at all,
and the render refuses a part of them; without them no domain connects
(ADR-0476).
The email Secret, named by
`api.botEmail.receive.credentials.secretName`, holds an access key under
`credentials.accessKeyKey` (`access-key` by default) and its secret key
under `credentials.secretKeyKey` (`secret-key`). It is limited to
receiving and deleting the messages of `api.botEmail.receive.queueUrl`
and changing how long one is hidden, to getting and deleting objects
under `prefix` of `bucket`, and to listing that prefix
(`s3:ListBucket`), without which an object that is gone reads as one
that cannot be reached.
`queueUrl`, `region`, `topic`, `s3Endpoint`, `bucket`, `prefix` and the
Secret are set together or not at all, and the render refuses a part of
them (ADR-0476).

The email send Secret, named by
`api.botEmail.send.credentials.secretName`, holds the password of
`api.botEmail.send.username` under `credentials.passwordKey`
(`password` by default). It is a credential of its own, apart from the
one garam's invitations go out with, and may send as the domains
organizations connect and as no other. `host` and `daily` are set
together or not at all, and `username` with the Secret (ADR-0476).
`api.botEmail.send.eventTopics` names the SNS topics that announce what
bounced or was reported, to `POST /mail/sns`; with none, nothing is taken
back and no organization is stopped by itself, at `stopReturns` or
`stopReports`.
The plugin registry credential key Secret, named by
`api.pluginRegistryCredentialKey.secretName`, holds a hex-encoded
32-byte key under `api.pluginRegistryCredentialKey.key`
(`plugin-registry-kek.hex` by default), which the organizations'
registry credentials are sealed under; it is never the machine
listener's key-encryption key, and without it a registry credential is
refused and every registry is read anonymously (garam-server ADR 0335).
The app connections Secret, named by `api.connections.secretName`,
holds the providers file under `api.connections.providers`
(`providers.json` by default), a hex-encoded 32-byte key under
`api.connections.key` (`connection-kek.hex` by default) which every
organization's app connection tokens are sealed under, and each
provider's client secret under the names `api.connections.clientSecrets`
lists; the providers file names those as files under
`/run/garam/connections`. The key is neither the machine listener's
key-encryption key nor the registry credentials' key; without the
Secret no app connection is offered (ADR 0342). The machine listener
copies the same files, since a cluster's connector asks it for a
connection's access token (garam ADR-0344).
A provider of that file names either `hosts`, where a gateway sends its
token, or `mcpServer` (`url`, and `resource` where the service asks for
one), a server garam calls itself, whose token no gateway is given
(ADR-0477). One with `mcpServer` names its `issuer`, and may name in
`accountField` the dotted path of the token endpoint's answer that says
which account was connected. Entries of one service name each other in
`sameServiceAs`. `personOnly` keeps its connections to work a person
asked for: in any other run a bot is listed none of their tools and a
call is refused. It is taken on an entry with `mcpServer` alone, since
garam sees no run of what a gateway sends. `everyScope` says that the
service asks for every permission it has whatever a bot uses; garam
answers it to the screens and does nothing else by it.
`chosenThereForEveryone` says that a person chooses the permissions on
the service's own page, and that the choice holds for everyone of the
account there (HubSpot); it too is answered to the screens alone.
`attribution` (`name`, an https `url`, and `mark`, a logo the apps hold)
says that the service asks to be named wherever its content is (garam
ADR-0483). It is taken on an entry with `mcpServer` alone. garam answers
what was read as `contentFrom`, and adds the line
`Content from <name> (<url>)` to what a bot's run writes as pages, tasks
and comments. Mail and Slack messages get no line yet, and the apps draw
none: do not add a provider that requires attribution to a deployment
until the paths that send by email and to Slack add it and the apps draw
it. A provider that changes between `hosts` and
`mcpServer`, or whose service changes its address, is given a new `id`
and connected again. Both processes refuse to start on a change of form
while a connection of the id is there, but a change of address they do
not see, and a replica still on the older file cannot. The tokens kept
would go to the new address.
One provider may be garam's own Slack app (garam-server ADR-0478), by
`slackApp` in place of `hosts` and `mcpServer`:
`{"id": "slack", "displayName": "Slack", "authorizationEndpoint":
"https://slack.com/oauth/v2/authorize", "tokenEndpoint":
"https://slack.com/api/oauth.v2.access", "revocationEndpoint":
"https://slack.com/api/auth.revoke", "clientId": …, "clientSecretFile":
…, "scopes": […], "slackApp": {"appId": "A…", "signingSecretFile": …}}`.
Its `scopes` are the permissions of ADR-0478 decision 16, and the
signing secret is one more file of the Secret, listed in
`clientSecrets`. While Slack's new signing secret takes the old one's
place, `nextSigningSecretFile` names the other, and both are taken.
`redirectUrl` then ends in `/v1/connections/callback`. The app is
registered at Slack with three addresses, where `<api>` is what comes
before `/v1` in `redirectUrl`: `redirectUrl` itself and
`<api>/v1/slack/link/callback` to return to, and `<api>/slack/events`
for its events. Slack's servers read a bot's picture at
`<api>/slack/pictures/`, without signing in. Slack asks the last one a signed question as it is
saved, so this release runs first. Until the answers ADR-0485 names are
written, `slackApp` is for garam's own test organization alone.
Take `slackApp` out of the file before going back to a release that does
not know it: that one refuses to start on the file.
A connection that is still there as `slackApp` is taken out is not
revoked at Slack, so disconnect it first, or remove the app in the
workspace.
`api.connections.callsPerMinute` bounds one bot's calls of one such
connection that one server process takes, 120 where empty; the bound
over the deployment is that times its replicas.
The SMTP password Secret, named by `api.mail.password.secretName`,
holds the mail service's SMTP password under
`api.mail.password.secretKey`, produced by whoever holds the mail
service's credential; it is required where `api.mail.username` is set.
Mail is off while `api.mail.smtpHost` is empty, and a username,
password Secret, console URL or topic set without it is refused at
render. A bounce or a complaint reaches garam only where
`api.mail.eventTopics` names the SNS topics the mail service publishes
to, subscribed to `<api.mail.consoleUrl>/api/mail/sns` (ADR 0359).
`api.emailSignUp` mails codes to sign up with (garam ADR-0421) and is
refused at render without `api.mail.smtpHost` or `api.trustedProxies`;
what comes before turning it on is in
`docs/architecture/deployment-needs.md` §Turning on sign-up with an
address. `api.accountDeletion` lets a person ask for their account to be
deleted (garam ADR-0420), in the api and the console, and is off until
the privacy policy is published. `api.orgExports` lets an owner prepare
and download the company's data (ADR-0479), and is off until what its
page says is built. `api.remoteDevices` serves the routes of
a person's remote devices, which do not exist while it is off, as it is by
default. Given a list of account GRNs in place of `true`, it serves them to
those accounts alone, and to any other they do not exist; an empty list is
off. `api.photoUploads` takes a person's new photo (ADR-0457) and is
off by default; a photo is kept in the store Cowork files are kept in,
and a deployment with no store keeps none. `api.remotePush` wakes their phones (ADR-0450), each service off
while its values are empty. `api.remotePush.apns` takes a topic, an
environment and the name of a Secret holding the team's push key, its ID
and the team's ID, under `AuthKey.p8`, `key-id` and `team-id` unless
`keys` names others. `api.remotePush.fcm` takes a project, a credential
type and a ConfigMap or Secret holding `credentials.json`, and
`tokenAudience` projects the pod's token for an `external_account`.
`api.defaultBotEngine` names the engine
a new bot is made with where its maker names none; empty is
`claude-code` (ADR 0437).

`cluster/key-material.sh <new-directory>`, beside this chart, produces
the five rows it is named for as files, and nothing else. It needs
`openssl` and nothing from this repository's tooling, so an operator
runs it from a checkout of the release being installed. It writes into
a directory it creates with mode 0700, every file at 0600, one
subdirectory per Secret named as the row names it, one file per key. It
prints the file names, their modes and a fingerprint of each, and never
a value: a certificate is fingerprinted as a certificate, a private key
by the SHA-256 of its public key, the JWKS by its own SHA-256 and the
key-encryption key by the first 16 hex digits of its SHA-256, enough to
tell a restored file from another and too few to help recover it. Its
options name the release's chart fullname, namespace and the machine
listener's external host, whose defaults are the ones above, and the
certificates' validity.

- **The key-encryption key (`ca-kek.hex`) is never regenerated in
  place.** Every message signing key is sealed under it and opens under
  no other (`docs/architecture/deployment-contract.md` §The
  key-encryption key cannot be regenerated). The script refuses a
  directory that exists, so a second run cannot overwrite one; and a
  directory it creates is the only copy until it is stored, so
  storing it (below) is part of the procedure. This cluster's
  key-encryption key, CA and server root are its own, never those of
  another installation.
- **`offline/server-root.key` belongs where garam cannot reach it.** It
  is not a row above and no Secret carries it: a certificate is renewed
  by signing a new one with it. The listener's certificate and the
  policy service's are valid 365 days from the run, so a renewal is on
  the calendar; the machine pod copies its pair at start, so a replaced
  pair is a rollout (§Key material and secrets).
- **The JWKS and the signing key are one pair.** Replacing one without
  the other leaves every call refused until the policy service restarts
  (it reads the JWKS once at start, ADR-0138), so they are produced
  together and replaced together.

What to keep: the whole directory goes to the secret store, from which
the Secrets are filled, and the printed lines are recorded beside it, so
a restore is checked against them (`runbook.md` §Recover). Writing to
the store is the operator's: the script's output is files and the store
reads files.

The script and its test, `cluster/key-material-test.sh`, run in
`make -C deploy/charts ci` as `chart-key-material`. The two scripts
under `deploy/local/minikube/` write throwaway material straight into a
Secret and share no code with it: they put the result where this one
does not, and the local ones keep an existing Secret where this one
refuses an existing directory.

Installing, upgrading and recovering the release is `runbook.md`,
beside this file.

## Key material and secrets

**No value in this chart is a secret, and none may become one.** Every
credential is named — a Secret and a key — and the chart creates no
Secret of its own.

Key material reaches a process as a file readable only by its owner
(ADR-0015), the binary refuses to start otherwise, and plain Secret
projection satisfies neither half of that rule
(`deployment-contract.md` §What the binary enforces about key material).
`templates/machine.yaml` renders the shape that
does satisfy it, and `templates/policy.yaml` renders it again for the
policy service's key (§The policy service). In the machine pod, an
initContainer running as `image.server.runAsUser`
copies the projected volume with `install -m 0600` onto a memory-backed
`emptyDir`. That volume is projected `0440`, so the pod's `fsGroup` —
`image.server.runAsGroup`, the same account — is what gives the copy a
group it can read the source under. The `emptyDir` it writes to is
world-writable with or without `fsGroup`, so the write is not what the
setting buys (measured 2026-08-26 on Kubernetes v1.36.3; this
repository pins no Kubernetes version).

Four files reach the process, and `machine.keyMaterial` names the Secret
each is read from and the key it is under: the listener's certificate
and key, the garam server root that signed them and that every caller
garam issues a credential to pins garam by, and the key-encryption key.
One authority signs that pair and nothing else, so an issuer that also
signs other workloads must not mint it (ADR-0040).

**The four need not sit in one Secret.** A file takes
`machine.keyMaterial.secretName` unless it names its own —
`certSecretName`, `keySecretName`, `serverRootSecretName`,
`kekSecretName` — and the pod projects each named key, from the Secret
holding it, into one directory: that key alone, so nothing else the
Secret carries is projected. Two Secrets is the layout of the one
deployment this chart has been rendered against (#1093): what issues
the listener's pair and what holds the key-encryption key are
different systems there. Moving the key-encryption key into the issued
Secret to fit one name would change how every message signing key is
sealed, which is not a packaging decision to take, per
`deployment-contract.md` §The key-encryption key cannot be regenerated.

**The copy is made once, and rotation is the deployment's other half.**
The listener re-reads its certificate and key on every handshake, so a
replaced pair is served on the next connection with nothing restarted
(ADR-0040). This chart renders the copy at pod start and nothing that
refreshes it, so a pair replaced in the Secret reaches the projected
volume and not the file the process opens: under this chart alone,
rotation is still a pod restart. Whatever a deployment adds to refresh
that copy carries both obligations
(`deployment-contract.md` §What the binary enforces about key material):

- It replaces the pair by renaming over the file, never by writing in
  place. A reader that opens a half-written file refuses the handshake.
- It satisfies the arrival rule on every refresh, not only the first:
  the file the process opens stays owned by that process with no group
  or other bit set.

The chart generates no key material, and the key-encryption key is why —
it cannot be regenerated, per `deployment-contract.md` §The
key-encryption key cannot be regenerated: a chart that minted one would
leave every key sealed under the first unopenable on its second install.
Supplying it, keeping it beyond the cluster's life, and choosing where
it lives are the deployment's.

## Message signing keys in OpenBao Transit

`machine.transit.signingKey` holds the keys garam signs messages with in
an OpenBao or Vault Transit key instead of sealing them under the
key-encryption key
([ADR-0104](../../../docs/architecture/adr/0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)).
It is off while `signingKey` is empty, and the render then carries no
variable for it. How Transit is reached is `machine.transit`'s other
values, which the space keys need either way (§The Cowork root key in
OpenBao Transit): `caSecretName` and one of `identityFile` and
`tokenFile` are required and the render refuses without each, naming
it. What the deployment owes OpenBao for the signing key — the key, the policy and the auth role — is
stated in
`deployment-contract.md` §A Transit provider for message signing keys.

- **The policy** grants `update` on `<mount>/keys/<key>/rotate` and
  `<mount>/sign/<key>` and nothing else of this key: those are the two
  calls garam makes with it.
- **The CA** is read from the Secret `caSecretName` names, under
  `caKey`, and projected as it is: it is public, so it is not copied to
  an owner-only file.
- **The namespace**, `namespace`, is the OpenBao namespace the mount and
  the auth method are in. garam sends it with every login, renewal and
  call, and sends none while it is empty.
- **The token arrives one of two ways**, and the render refuses both and
  neither.
  - **garam logs in**, where `identityFile` is set. The chart projects a
    token of the pod's own service account there, for `identityAudience`
    alone and for `identityExpirationSeconds`, and garam presents it to
    the auth method at `authMount` as `authRole`, which is then
    required. The kubelet renews the file in place before it expires and
    garam reads it at each login, holding the OpenBao token in memory
    alone. The kubelet writes the file 0640 to the pod's `fsGroup`,
    which is the one key file whose group may read it (ADR-0379
    decision 11). The role in OpenBao binds the workload's account
    (§Workload identities) and the same audience.
  - **Something the deployment runs writes a token**, where `tokenFile`
    is set, as the path the binary reads on every call. The file is held
    to the arrival rule above — owned by `image.server.runAsUser`, no
    group or other bit — and replaced by renaming over it.
    `machine.podAnnotations` is how a writer that injects itself into
    the pod, such as OpenBao Agent's injector, is asked for; the chart
    renders no writer and no volume for one.

  `machine.transit.identityFile` is empty by default and
  `/run/garam/openbao/token` is the path `api.transit` uses.

## The Cowork root key in OpenBao Transit

`api.transit` names the Transit key every Cowork space key is wrapped
under
([ADR-0379](../../../docs/architecture/adr/0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)).
It is required: `serve api` does not start without a root key, and the
key file `GARAM_COWORK_DEV_KEY_FILE` it takes instead in development is
not a value of this chart. The values work as `machine.transit`'s do
above, and the two may name one OpenBao. garam logs in with the api
pod's service account by default, so `api.transit.authRole` is required
and `api.serviceAccount.name` names an account no other workload runs
as: with it empty the pod runs as the namespace's `default`, which every
other pod without a name does too. A deployment that writes a token file
empties `api.transit.identityFile` and sets `api.transit.tokenFile`.

`machine.transit` names the same Transit key for the machine listener,
which seals and opens what people and bots write to bots under the same
space keys, so `machine.transit.coworkKey` is the key
`api.transit.coworkKey` names and both are reached at one OpenBao: the
render refuses an `address`, a `namespace`, a `mount` or a `coworkKey`
that differs between the two. It is required as the api's is. Give each
workload its own service account and its own role: the api's encrypts,
decrypts and rewraps under the Cowork key, and the machine listener's
encrypts and decrypts alone.

An api from before the sealing must not run beside one that seals: it
loses wakes and miscounts pages. The upgrade from it sets
`api.recreate: true`, which stops every old api pod before a new one
starts, and is a short outage. `api.coworkSealing` is whether the rows
written before the sealing are sealed. It is false until a deployment
sets it, as the last step once no such pod is left, and until then those
rows stay in plaintext, which `garam_cowork_unsealed_rows` and
`garam cowork status` count.

`api.sealWords` is whether what bots are told and the words of orders are
written sealed (ADR-0479), by the api and the machine listener together.
It is false until only releases that know migration 000294 are left: a
pod of an earlier one, which may have the value too, reads a sealed order
as missing. Both are read either way, and turning it on is a rolling
deploy. Once it was on, `garam cowork unseal --words` runs to its end
before any `helm rollback` to such a release.

`api.staffReaders` lists the accounts that are garam's staff, who read
what an owner allows (ADR-0479). Empty, there is none. It is refused at
render without `api.sealWords`, and the api does not start with it while a
row is in plaintext. Nobody is named before the list of
`docs/architecture/deployment-needs.md` §Garam staff access is gone
through.

What the operator creates in OpenBao, the policy text and the auth role
among them, and how the root key is rotated and the pages unsealed, are
`docs/architecture/deployment-needs.md` §Cowork root key.

## The policy service

`templates/policy.yaml` deploys `policy serve` (ADR-0146), and
`templates/policy-migrate.yaml` its migration as a hook, as
`migrate.yaml` does the platform's. The service keeps a database of its
own (ADR-0130), named by `policy.database`; `policy serve` applies no
migration, so the Job runs before it.

It serves gRPC over TLS on 8443 and in no other way (ADR-0138). Its
probes answer in plaintext on 8091, which is why the Service names two
ports: `/healthz` for liveness and `/readyz` for readiness, the latter
with `timeoutSeconds: 3` because readiness is bounded at 2s inside the
process.

**The key file is not plain Secret projection.** The process refuses a
key file it does not own or that any group or other bit is set on
(ADR-0015), so the pod does as the machine pod does
(§Key material and secrets): its `tls` init container, running the
image `machine.copyImage` names, copies the pair out of a projected
`0440` volume with `install -m 0600` onto a memory-backed `emptyDir`,
and the pod's `fsGroup` is `image.policy.runAsGroup`. One image
serves both pods rather than a second pinned digest.
`policy.tls.secretName` names the Secret, `certKey` and `keyKey` the
keys under it, and only those two keys are projected. The certificate
must name the Service host `<release>-garam-policy`, which is the host
the platform dials by default. Both files are read once at start, so a
rotation is a rollout.

**The issuer's keys are fetched, not mounted.** `policy serve` reads
the `jwks_uri` of the discovery document at `POLICY_TOKEN_ISSUER`
over https, keeps the keys, and fetches again, no more than once a
minute, when a token names a key it lacks. While the issuer is away it
verifies with the keys it has; until its first fetch it answers not
ready. `policy.issuerCa` names the CA of the issuer's certificate when
the image does not trust it.

`POLICY_TOKEN_ISSUER` is rendered from `api.policy.tokenIssuer`, the
issuer `serve api` signs under, so the one value is both sides' and
they cannot disagree. The listen and health addresses are fixed in the
template, as every other workload's ports are.

## Delivering the policy feed

`api.policy` holds where `serve api` delivers the policy feed and what
it signs the delivery with
([ADR-0140](../../../docs/architecture/adr/0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md)).
The render always carries its variables, because this chart deploys the
service they reach: `api.policy.address` is empty by default and then
names the policy service this chart renders, `<release>-garam-policy`
on 8443, and a deployment that runs the service elsewhere sets it. The
feed is a flag in garam's own database, off in a fresh one, and an
address with the feed off delivers nothing. So the chart runs `garam
policy-feed ensure` as a `post-install` and `post-upgrade` hook
(`templates/policy-feed.yaml`, [ADR-0240](../../../docs/architecture/adr/0240-the-chart-turns-the-policy-feed-on-after-every-install-and-upgrade-and-garam-policy-feed-status-reads-it.md)):
it starts the feed when it is off and touches nothing when it is on, so
an install, an upgrade and a database restored with the feed off all
end with it on. `garam policy-feed status` prints whether it is on and
what the outbox holds. `migrate.policyFeed: false` renders no hook, for
a deployment whose operator switches the feed by hand with `start` and
`stop`. `tokenIssuer`, `caSecretName` and `signingKeyFile` are
required and the render refuses without each, naming it: garam refuses
to start holding part of the setting.

- **The CA** is read from the Secret `caSecretName` names, under
  `caKey`, and projected as it is: it is public.
- **The signing key reaches the api container one of two ways.**
  `signingKey.secretName` names a Secret and `signingKey.key` the key
  it is under (`signing.pem` by default); the chart projects that key
  alone, and an init container running the image `machine.copyImage`
  names copies it with `install -m 0400` onto a memory-backed
  `emptyDir`, as the account the pod runs as, so the file the binary
  reads at `/run/garam/policy-signing/<key>` is owned by
  `image.server.runAsUser` with no group or other bit (ADR-0015). The
  pod's `fsGroup`, `image.server.runAsGroup`, is what lets the copy
  read the `0440` projection. The key is read once at startup, so a
  replaced key is a rollout. The other way is `signingKeyFile`, where
  in the container the binary reads the key when something the
  deployment runs writes it there: `api.podAnnotations` is how a writer
  that injects itself into the pod is asked for, and the chart renders
  no volume for it. Naming both is refused, naming
  `api.policy.signingKey.secretName`. The key itself is not in this
  chart, which creates no Secret.

`serve machine` delivers nothing, but it asks the same service to
decide every send, with the same address, root and issuer, which it
reads from `api.policy` so that the two callers and the service cannot
disagree. Its signing key is the same key at a path of its own: either
`machine.policy.signingKey`, copied from a Secret by an init container
on the terms above into the same `/run/garam/policy-signing/` directory
(the machine pod already has the `fsGroup` the copy needs), or
`machine.policy.signingKeyFile`, written in the machine pod by what the
deployment runs (`machine.podAnnotations`) and held to the same arrival
rule. The render refuses with neither, naming
`machine.policy.signingKeyFile`, and with both, naming
`machine.policy.signingKey.secretName`.

## The identity issuer

`identity` turns on garam's OIDC issuer and names the first-party
services' keys
([ADR-0141](../../../docs/architecture/adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)).
Both are off while empty, as the binary leaves them, and
`docs/architecture/deployment-contract.md` §The identity issuer is off
until it is named states what each requires.

- **`identity.issuer`** renders `GARAM_IDENTITY_ISSUER` on `serve api`
  and `serve machine` from one value. It is signed with the key
  `api.policy.signingKeyFile` and `machine.policy.signingKeyFile` name:
  the issuer has no key of its own. The render refuses what the binary
  refuses at start, naming `identity.issuer`:
  - a spelling other than an https URL with a lowercase host, no empty
    port, the path `/api` and no trailing slash;
  - a value equal to `machine.issuer`;
  - a value that differs from `api.policy.tokenIssuer`, since the
    policy service trusts one issuer: set both to the same value;
  - no signing key file on the workload. The binary only logs this and
    leaves the issuer off, which a deployment that named an issuer has
    not asked for, so the render refuses it.

  The binary also takes http on a localhost name, which
  `deploy/local` serves its site on; the render refuses it.
  With the issuer, `serve api` gets `GARAM_IDENTITY_CLIENTS`: the
  console, a web client returning to `<site.consoleUrl>/auth/callback`;
  the desktop app, a native client returning to
  `http://127.0.0.1/callback` on any port (garam ADR-0340); and the
  phone app, a native client that signs a person in from its own screens
  ([ADR-0452](../../../docs/architecture/adr/0452-the-phone-app-signs-a-person-in-from-its-own-screens.md)).
  `api.google.appClientIds` and `api.apple.appClientId` name the client
  ids whose ID tokens it may sign in with.
- **`identity.secondKey`** renders `GARAM_IDENTITY_SECOND_KEY_FILE`
  from `file` and, where set, `GARAM_IDENTITY_SECOND_KEY_UNTIL` from
  `until` on `serve api` and `serve machine`, beside
  `GARAM_IDENTITY_ISSUER`
  ([ADR-0334](../../../docs/architecture/adr/0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md)).
  `file` is a path in both containers, written there the way
  `api.policy.signingKeyFile` is, and `until` an RFC 3339 time.
  Replacing the signing key is three deployments, in the order
  `docs/architecture/deployment-contract.md` §The identity issuer is
  off until it is named gives: the new key as `file` with no `until`;
  the new key as the signing key and the old as `file`, with `until`
  past the longest token's life and the verifiers' key cache; then
  neither. The policy service fetches the key set from the issuer, so each
  step reaches it with no rollout. The render refuses an `until` with no `file`, which the
  binary refuses at start, and a `file` with no `identity.issuer`,
  which nothing would publish.
- **`identity.serviceKeys`** renders `GARAM_IDENTITY_SERVICE_KEYS_FILE`
  on `serve machine` alone, the one process that reads it, and mounts
  the file there. `secretName` is the Secret and `key` the key it is
  under, `service-keys.json` by default. Set, `machine.tokenUrl` must
  end in `/oauth/token`, which the binary requires of a listener
  holding the file, and the render refuses it otherwise. The principals
  that file authenticates are answered a token only where the issuer is
  on too, so a deployment sets both.
- **`identity.appDeployments`** renders `GARAM_APP_DEPLOYMENTS` on
  `serve machine` and `serve api` as JSON: by app slug, each
  deployment's `server`, `audience`, `level` and `scope`
  ([ADR-0207](../../../docs/architecture/adr/0207-where-an-app-runs-is-the-platforms-configuration-read-through-each-installation.md)).
  Empty renders nothing. The binary refuses at start a server that is
  not an https URL, an audience garam's own tokens are accepted for,
  such as `policy`, and one audience on two apps, and a `scope` that
  is not 1 to 32 of the app's actions, each once, a `scope` holding
  `codehub:repo.secrets`, which no bot's token carries, and a `scope`
  at level 0 or 1, which no token for an organization's bot is signed
  at. A bot's service is filled from `scope`, so a deployment with none
  is no bot's service, and a cluster bot's delegated exchange for it is
  refused; a bot's own service token is as before. For codehub the
  scope is `codehub:repo.read`, `codehub:repo.write` and
  `codehub:repo.propose`, at level 2
  ([ADR-0431](../../../docs/architecture/adr/0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md)
  decision 5). An image from before `scope` refuses the unknown member
  at start: add `scope` together with the new image, and take both back
  together on a rollback.

**The file is read from a Secret, though it holds no secret.** The
chart reads every file it mounts from a Secret, the public ones too
(`policy.issuerCa`, the policy and Transit CAs), so a cluster owner
supplies one kind of object and the secret store that already writes
the others writes this. A ConfigMap would be the one exception and would
need a second path for the same hand-off. The cost is that a Secret
suggests the file is sensitive; it is not (`deployment-contract.md`
§The identity issuer is off until it is named), and nothing in the chart
treats it so.

**A change reaches the file without a restart.** The binary re-reads it
on every authentication. The volume is mounted as a directory and not by
`subPath`, because a Secret mounted by `subPath` never receives an
update, so a key added or removed in the Secret reaches the running pod
after the kubelet's next sync. Removing a compromised key refuses it
from the request after that.

- **`identity.serviceJwksUrls`** renders
  `GARAM_IDENTITY_SERVICE_JWKS_URLS` on `serve machine` alone, the map
  as a JSON object from an app slug to an https URL. A slug named there
  is read from its URL and not from `identity.serviceKeys`, which stays
  for the slugs it does not name. Set, `machine.tokenUrl` must end in
  `/oauth/token`, and the render refuses it otherwise. The pod must
  reach each URL, and the certificate behind it is verified against the
  image's system roots: no private root can be named for it.

## Pinning a version

A release also publishes this chart as an OCI artifact
([ADR-0181](../../../docs/architecture/adr/0181-a-release-publishes-the-chart-as-an-oci-artifact-under-the-release-version-and-a-consumer-pins-it-by-digest.md)),
to the repository `garam/charts/garam` of the registry the images go
to, under the release's version: `release.yml`'s `chart` job packages
it with `--version` and `--app-version` set to the release version, so
the chart and the images carry one version, and pushes it with
`make -C deploy/charts chart-publish`. The job records the digest the
registry answers with in its step summary, and a deployment pins the
chart by that digest. The job runs beside the release and the release
does not wait for it, so a release exists whose chart is not yet
published: the repository is created by the infrastructure repository,
and a run of the job before it exists fails with the repository not
found, which re-running the job after it exists repairs. The chart is
also referenced by a git ref of `garamsh/garam` — a tag, or a commit
SHA, which cannot come to mean something else.

`Chart.yaml`'s `version` moves when the chart changes and names no
garam version; the published artifact's version is the release's, set
when it is packaged, so the two are different numbers by design.

The images are pinned separately, through `image.server.tag`,
`image.web.tag`, `image.site.tag` and `image.policy.tag`. A release is a
git tag, `vH.M.L`, `vH.M.L-dev.N` or `vH.M.L-rc.N`
(ADR-0432), and the image tag is that tag with the `v` dropped; one
commit publishes every image under one version, so a deployment pins
one version across them (ADR-0039). A release tag is immutable, so
the tag answers what is deployed on its own. Each image has one
repository, `garam/server`, `garam/console`, `garam/site` or
`garam/policy`, and a development build is in the same one, tagged by
a commit prefix or `X.Y.Z-<prerelease>` rather than a release tag
(ADR-0071,
[ADR-0134](../../../docs/architecture/adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md)),
so running one sets the tag alone, and pins a build nobody released.
A release publishes `garam/policy` with the other images.

**A digest is optional and names the bytes.** `image.server.digest` and
`image.web.digest` render after the tag rather than in place of it —
`repository:tag@digest`, the form a kubelet resolves by digest — so the
tag goes on naming the version a deployment chose and the two are one
value a reader holds in one place. Against a release tag it restates
what an immutable tag already fixes; what it is for is an image mirrored
into a registry that is not, and a deployment whose policy is that a
reference names bytes.

A deployment must be able to pull both references, and how it does that
is not garam's to decide: the registry admits no anonymous pull and the
credential it issues expires. `image.pullSecrets` is one way to supply
one and the chart does not require it; a node credential minted per pull
is another.

**`0.1.0-dev.1` is the first released version.** `v0.1.0-dev.1`
(then `v0.1.0`) ran `.github/workflows/release.yml` on 2026-09-01, and
both repositories hold `0.1.0-dev.1` (then `0.1.0`) under the digests
the release that tag created records (ADR-0039). The two tags stay
required all the same: the version a deployment runs is its own to
name, and a default here would go on naming `0.1.0-dev.1` once the next
release lands, with nothing in the chart changed to say so. `Chart.yaml`
still carries no `appVersion` — ADR-0042 records that the change
publishing the first release sets it, and no change since has.

## What keeps it true

`make -C deploy/charts ci` is the entry point, and `make ci` runs it.
helm comes from the pin in `deploy/charts/Makefile`, so nothing is
installed by hand and every run takes one version. It reports what it
covered and fails when a count is zero:

- `chart-lint` — `helm lint --strict` against each value file in `ci/`.
- `chart-render` — `helm template` against each, so a template that
  cannot render fails, and the environment comparison above against the
  names the source reads: `envOr` in `platform/internal/cli/`, which
  wraps the module's only `os.Getenv` call, the schema in
  `platform-web/src/env.ts`, and the `required(...)` calls in
  `policy/crates/server/src/config.rs`.
- `chart-identity` — the identity comparison against
  §Workload identities. Every rendered Deployment and Job is a workload
  that table declares, every account the chart renders is one a workload
  runs as, the value files that name none render none, and every render
  is repeated under a second release name and must come out identical.
- `chart-names` — `helm template` under the longest release name Helm
  accepts, and every object name the renders carry held to 63
  characters, which an apply enforces and a render does not. A render
  that fails fails the target: each lands in a file before its names are
  read, so a failure cannot pass as a value file that named nothing
  while the other kept the count above zero.
- `chart-labels` — the chart packaged under a version holding `+`, as a
  pull by digest names it, and rendered against each value file. Every
  `helm.sh/chart` and `app.kubernetes.io/*` label value must be one the
  apiserver accepts; the `helm.sh/chart` value must carry the packaged
  version, so a render that ignored it fails rather than passing.
- `chart-guards` — each value file under `ci/refused/` rendered on top
  of `minimal-values.yaml`, and refused by the guard it is named after:
  the failure must be an `execution error` from a template, opening with
  the value the file is named for. A value refused for several reasons
  has a file per reason, `<value>--<case>.yaml`, each with a line
  `# expects: <fragment>` that the message must also contain, so two
  refusals of one value are told apart. A refusal for any other reason —
  a values file helm cannot parse, a template that stopped somewhere
  else — is not that guard firing. `minimal-values.yaml` must still
  render, so a chart that refused everything fails here instead of
  passing every case above.
- `chart-unittest` — the `helm-unittest` suites under `tests/`, over the
  renders of the two value files, and `helm template` for the
  `kubeVersion`, which the suites do not read:
  - `security_test.yaml` — every Deployment and Job sets
    `runAsNonRoot: true`, a `seccompProfile` type and an integer
    `runAsUser` on the pod, and every container, init containers
    included, refuses privilege escalation and drops `ALL`.
  - `replicas_test.yaml` — what ADR-0178 asks of each of the five
    workloads: two replicas, three for `web` in the full values, a
    PodDisruptionBudget of `maxUnavailable: 1`, a spread of `maxSkew: 1`
    over `kubernetes.io/hostname` with `DoNotSchedule` selecting the
    workload's own pods, a `RollingUpdate` of `maxUnavailable: 0` and
    `maxSurge: 1`, and a policy Service with `clusterIP: None`; the
    preStop sleep and grace period ADR-0408 asks of each; and with each
    of `api.recreate` and `machine.recreate`, `Recreate` on that workload
    and on nothing else.
  - `owner-files_test.yaml` — how a Secret's files reach the process as
    files it owns, in each of the eleven copies the chart makes: the
    machine listener's key material and the policy service's pair,
    installed 0600, the signing key, the app connections' files and the
    SVID of api and machine, and the Apple key, the registry credential
    key and the file store's credential of api, installed 0400. Each is
    made by an init container that sets no `runAsUser` of its own, so the
    file is owned by the pod's account, in a pod that names a non-root
    `runAsUser` and an `fsGroup`, onto a memory-backed directory the
    process mounts read-only; the process of each copy with a file also
    reads the path the copy wrote. It also reads how the OpenBao identity
    reaches api, in the minimal render, and machine: a token for one
    audience with an expiry, in a pod whose `fsGroup` is the group its
    containers run in, mounted read-only where the process reads it.
  - And Kubernetes 1.30 renders while 1.29 is refused.
- `chart-key-material` — `cluster/key-material-test.sh`, which runs
  `cluster/key-material.sh` (§Producing the Secrets for a cluster)
  against a throwaway directory and holds the files it writes, their
  modes, that the certificates chain to the root and name the Services,
  that the JWKS is the signing key's public half, that nothing it wrote
  reaches the terminal, and that a second run into the same directory is
  refused.
- `chart-package` — `helm package`, then a search of the unpacked
  artifact for `cpu` and `memory` as keys. Every file not excluded
  ships, `ci/` included, so a value file reaches a consumer without
  passing the eight above, each of which reads the source tree instead.
  This file ships in the artifact too, so it names the two as words
  rather than as keys.

The comparisons are what an executable artefact buys over prose: a
variable added to the source and not to the chart, or an account name
that moves with the release name, fails the check instead of being
discovered by a deployment.

## What the checks are complete over

A check that fires correctly says nothing about what it never reads, so
what each is complete over is recorded here rather than inferred.
`chart-render`, `chart-identity`, `chart-names`,
`chart-unittest` and
`chart-package` each point here in the line they print.

- `chart-lint` and `chart-render` are complete over **templates that
  produce YAML**: one that cannot render fails. Neither asks an
  apiserver whether the YAML it produced would be accepted.
- `chart-render` is complete over **environment names**, exactly: every
  name the source reads is rendered or declared unset, and every name
  rendered is read. It reads no value — a name rendered with the wrong
  value passes. What the Go source reads is the `envName` block in
  `platform/internal/cli`, not a pattern over the calls that read it, so
  a wrapper around `envOr` cannot quietly shrink what this covers: the
  target refuses a second read of the environment under `internal|cmd`
  and refuses a name written at a call site instead of declared there.
  The web half is `platform-web/src/env.ts` parsed for its own shape,
  and it carries no such guard — a module reading `process.env` directly
  would be a name this check never sees. The policy half is the
  `required("NAME")` calls in `config.rs`, and the target refuses a
  second read of the environment (`std::env::var`) anywhere under
  `policy/crates`, so a read outside `required` cannot hide a name. It
  reads Rust source by pattern, which a macro building a name would
  evade.
- `chart-identity` is complete over **pod identity**: which account each
  Deployment and Job runs as, whether every account rendered is one a
  workload runs as, and whether either moves when the release name
  changes. It reads no annotation — an account carrying a key no
  platform binds a role through passes.
- `chart-names` is complete over **rendered object names against the
  63-character limit**, under the longest release name Helm accepts. It
  reads the name and nothing else: a name inside the limit but wrong, or
  any other field an apiserver would refuse, passes. It asks no
  apiserver either — it holds one rule that an apply enforces, which is
  why the rule is written here rather than discovered there. It reads no
  image either.
- `chart-guards` is complete over **the values named by the files in
  `ci/refused/`**: each must refuse the render and name the value its
  filename names, with the fragment its `# expects:` line gives, and
  `minimal-values.yaml` must still render. It reads no other value — a
  value documented as guarded and given no file there passes, which is
  why a new guard lands with its file.
- `chart-unittest`'s security suite is complete over **the PodSecurity
  `restricted` fields of every Deployment and Job rendered**. It reads
  `runAsNonRoot`, the `seccompProfile` type and `runAsUser` on the pod
  spec only: `restricted` admits them on a container instead, so a
  workload that moved them there fails though an apiserver would admit
  it. It reads no other field of a security context and no other kind of
  workload, and asks no apiserver. Which user an image actually runs as
  is the image's fact, not this render's.
- Its replicas suite is complete over **the replica count, budget,
  spread, rollout, preStop and the policy Service's headlessness** of the
  five workloads it names, as the two renders state them. It reads no
  scheduler: whether a pod is placed, or whether a drain is refused, is
  not read.
- Its owner-files suite is complete over **the mode, owner and directory
  of the eleven copies, and the group and directory of the two OpenBao
  identities**, as the render states them: the mode is what the copy's
  command installs and the owner is the account the copy runs as. It
  reads no running pod, so a runtime that ignored `fsGroup` would pass
  it.
- `chart-package` is complete over **two resource names in the published
  artifact**: no file `helm package` ships sets `cpu` or `memory` as a
  key. It reads no third name, so a figure under `ephemeral-storage` or
  an extended resource passes, and it reads no render — a figure a
  deployment sets in its own values is that deployment's and reaches no
  file this opens.

`chart-package` reaches one thing §Not established in
`docs/architecture/deployment-contract.md` says garam does not publish:
a resource figure. Nothing stops the chart from publishing an answer to
the rest — a read-only root filesystem, a bound on startup — and each
of those stays reviewed rather than checked.

Nothing checks the rest of what a pod carries — volumes and mounts,
probe paths and ports, the security-context fields the security suite
does not read, the hook annotations on the migrate Job. Each is reviewed
rather than checked.

Two things sit outside any of them:

- A deployment setting `serviceAccount.create: false` renders no
  account, and nothing here can see the object it supplies instead — nor
  whether the name it sets is the one its infrastructure repository
  binds a role to. That agreement is the contract §Workload identities
  states and no check in this repository can reach.
- A digest a deployment sets is a value no check here reads. Nothing
  pairs it with the tag beside it either: which digest a tag resolves
  to is the registry's fact and no target opens a registry, so a pair
  naming two different images renders, pulls the digest, and leaves the
  tag naming a version that is not running.
- `web.apiUrl` must name the api Service the release renders, and
  nothing here checks it: the value is a string the chart passes
  through, and the process reads it when it starts. The image holds no
  address, which `make web-image-e2e` and `make site-image-e2e` read.

## What it is not

**It renders nothing that refreshes the key-material copy.**
§Key material and secrets states what a deployment adds and what that
addition owes. Rendering it here would move an obligation
`deployment-contract.md` §What the binary enforces about key material
places on the deployment, and what a refresher
reads, how often, and what it does with a renewed pair that does not
chain to the root already loaded are decisions rather than packaging.
#1093 carries the case for taking them; until they are taken, rotation
under this chart alone is a pod restart and no value here changes that.

**It offers no Secret reference for `api.google.clientId`.** The client
identifier is not a credential — `client_id` is a parameter of the
authorization request the browser is redirected to (RFC 6749 §4.1.1) —
so the chart renders it as a literal beside `redirectUrl`, and only
the client secret is a Secret reference. A deployment holding the
identifier in a Secret today supplies it here as a value instead,
where it lands in that deployment's values file beside every Service
and Secret name the chart already asks for.

`deploy/local/` is untouched by this chart and is not derived from it.
The compose stack and the minikube manifests there are development
artefacts with no ingress, no issued certificate, and images that exist
only on the machine that built them. Nothing in this chart is a starting
point for that, and nothing there is a starting point for this.
