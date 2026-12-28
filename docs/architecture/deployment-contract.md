# Deployment Contract

What a garam deployment must plan for that no manifest can carry: what
readiness reports, what bounds termination, how the migration fails,
what the binary enforces about key material, and what is not known.

## Contents
- What it is
- What readiness reports
- Operator key and enrollment rollout
- What the binary enforces about key material
- The key-encryption key cannot be regenerated
- A Transit provider for message signing keys
- The Cowork's root key
- The message issuer is kept for the deployment's life
- The migrate job
- Termination
- The PodSecurity level is the deployment's
- Replicas, spreading and rollout
- Turning on an organization's botInternet
- Releasing the declarations of interface 1 release 0.18.0
- Not established
- Decisions this rests on

## What it is

The chart at `deploy/charts/garam/` is the description of a garam
deployment ([ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)).
It is authoritative for everything a deployment *sets* — the images, the
ports, every configuration value, the mounts, and the shape key material
arrives in — and `make -C deploy/charts ci` checks it against the source
rather than against a reader's attention.

**This document is authoritative for what the binary does with what the
chart sets, and for what is not known.** Where the two could both answer
a question, the chart answers it. Nothing here restates a value the
chart carries: the ports table, the configuration table, the image
references and the database connection each moved into
`deploy/charts/garam/values.yaml` and the templates beside it, because
two descriptions of one deployment is the defect ADR-0042 exists to
remove.

Where the chart answers, this document names what it answers for rather
than leaving a boundary that says only what is absent here
([ADR-0058](./adr/0058-a-responsibility-document-routes-to-the-artifact-that-enforces-a-rule.md)).
`deploy/charts/garam/README.md` §Pinning a version is authoritative for
what `Chart.yaml`'s `version` names and when it moves (ADR-0042,
[ADR-0057](./adr/0057-a-template-edit-moves-the-chart-version-and-a-reviewer-is-what-checks-it.md)) —
a rule no responsibility document held or reached before this route.
`deploy/charts/garam/README.md` §What it renders is authoritative for
what each template renders and for what follows from that — the update
strategy
every Deployment sets and what an upgrade costs in service under it,
and the hook phase the migration Job runs in.

Each image has one repository, named `<publishing repository>/<image>`
([ADR-0134](./adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md)):
`garam/server`, `garam/console`, `garam/site`, `garam/policy` and
`garam/chat`, which the chart's `image.*.repository` names. A release
publishes all five, and the chart itself as an OCI artifact under the release's
version, pinned by digest
([ADR-0181](./adr/0181-a-release-publishes-the-chart-as-an-oci-artifact-under-the-release-version-and-a-consumer-pins-it-by-digest.md)).
No image holds an address chosen when it was built
([ADR-0150](./adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md)).
The tag says what a build is. A release is a git tag, and the image
tag is that tag without the `v`
([ADR-0039](./adr/0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)).
The tag is `vH.M.L`, `vH.M.L-dev.N` or `vH.M.L-rc.N`, and
`tooling/release-version.sh` is authoritative for the form and refuses
every other tag
([ADR-0432](./adr/0432-a-release-is-vh-m-l-most-releases-raise-l-and-only-the-highest-is-latest.md)).
Most releases raise L; M is raised only for a decisive, broad change to
the product, and H where what exists is replaced. The same script says
how the GitHub release is marked: a `-dev.N` or `-rc.N` release is a
pre-release and not latest, and the highest `vH.M.L` is latest. A
development build a person made and pushed carries a commit-derived or
prerelease tag outside `X.Y.Z-dev.*` and `X.Y.Z-rc.*`
([ADR-0071](./adr/0071-a-development-image-shares-the-release-repository-and-its-tag-says-it-is-not-a-release.md)),
so a deployment running one sets the tag alone.
`docker-bake.hcl` is authoritative for which development
references this repository produces, and refuses every other tag
before it builds; `README.md` §Development images is the procedure.
The test image is none of these: it is for another repository's CI,
no deployment runs it, the chart names it nowhere, and since
2026-12-09 no registry holds it (ADR-0093 §Errata)
([ADR-0092](./adr/0092-a-test-image-is-published-to-ghcr-from-dev-and-no-release-carries-it.md),
[ADR-0093](./adr/0093-an-operator-pushes-the-test-image-to-the-accounts-ecr.md)).

It records what is. Changing any behaviour named below is a decision,
not an edit here. Every claim names the path it can be checked against,
per `docs/convention/documentation.md` §Keep it current; where the
source answers a deployment question with nothing checkable,
§Not established says so rather than guessing.

The client-CA prohibition below originates in the consuming repository's
own record (`garamsh/gitops` issue #3), restated here against the source
it is checkable in. That repository had not agreed to consume the chart
when it was read on 2026-08-25, and ADR-0042 assumes nothing about
whether it will.

## What readiness reports

Dependencies each process reports (`platform/internal/cli/serve.go`,
`platform/internal/cli/machine.go`):

| Process | Readiness dependencies |
|---|---|
| `serve api` | the database alone |
| `serve machine` | the database alone |
| `policy serve` | the database alone, on a plaintext port of its own (`policy/crates/server/src/probes.rs`) |
| web | none — it reads nothing, so an API outage takes no replica out of rotation ([ADR-0023](./adr/0023-web-probes.md)) |

The chart deploys the policy service with its own database and its own
migration (§The migrate job), and no `serve authz`: neither the chart,
the local compose files nor the minikube manifests run that process,
and no listener dials it
([ADR-0146](./adr/0146-the-platform-decides-through-the-policy-service-which-stores-an-organizations-policies-and-holds-its-role-links.md)).
The command itself is removed
([ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)).

The semantics, fixed in `platform/internal/health/health.go`:

- A single readiness answer is bounded at two seconds inside the
  process. That is fixed in the binary; a deployment cannot change it.
- Readiness fails whole as soon as one dependency fails, naming that
  dependency and nothing else. There is no partial readiness and no
  per-route readiness.
- Liveness answers for the process alone and reads nothing outside it.

Two sentences a consumer must plan against:

- `serve api` readiness includes database reachability, so every replica
  leaves rotation together whenever the database is unreachable. Each
  answer is bounded at two seconds inside the process; how sustained the
  unreachability must be before withdrawal follows is set by the
  deploying platform's probe configuration, not by garam. The duration
  of that window is a property of the platform's database topology and
  maintenance procedure, not of garam.
- No process listens for policy changes: the platform decides through
  the policy service and the only `LISTEN` left is the watch relay
  (`platform/internal/watch/postgres/postgres_relay.go:152`;
  [ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)).
  A policy outage therefore does **not** leave rotation either:
  readiness reports the database alone, what a replica cannot serve
  without
  ([ADR-0029](./adr/0029-readiness-reports-what-a-replica-cannot-serve-without.md)).

garam takes one position on probe tolerance and no other. The chart
sets `timeoutSeconds: 3` on the readiness probe of `api`,
`machine` and `policy`, because a readiness answer is bounded at two
seconds (inside `policy serve` too, `probes.rs`) and a
probe timing out at the platform's one-second default would report its
own deadline instead of the dependency that failed. That value is
literal in those templates — no chart value moves it — and `web`'s
readiness probe carries none of it, so that one workload takes the
platform's default. Every other probe field —
`failureThreshold` and `periodSeconds` among them — is the platform's
default or the deployment's own choice, never a decision made here.

## Operator key and enrollment rollout

**Off until a deployment sets it.** garam serves key issuance and the
private_key_jwt exchange
([ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md))
once `GARAM_MACHINE_TOKEN_URL` is set. The chart renders it from
`machine.tokenUrl` on both `serve api` and `serve machine`, and renders
it on neither while that value is empty, its default
(`deploy/charts/garam/README.md` §Values a deployment must supply).
`garamsh/aurora` adopted the workflow below for its deployment:
aurora#663, merged 2026-10-18T18:14:09Z as
0a14d255f158291c132cbfed63437580d85de5dd, sets
`GARAM_MACHINE_TOKEN_URL` on both processes to the machine Service's
in-cluster name. Its operator authenticates by key: aurora#664's
post-merge comment of 2026-10-19
(https://github.com/garamsh/aurora/pull/664#issuecomment-6257270142)
records version 0.2.0 running with its key and no exchange failure,
and the bot ready at 00:44:37Z.

- Set `machine.tokenUrl` to the one absolute https URL of the machine
  listener's `/oauth/token` that every operator and control service
  reaches it by, directly or by TCP passthrough, so the TLS each meets
  is the listener's own. The URL carries no user information, query or
  fragment; the render refuses any other shape, as the binary does at
  startup. Keep it for the deployment's life. A keyed Operator names it
  as its audience byte for byte, so changing it refuses every such
  Operator until each is re-keyed with the new value. Unset, `serve api`
  issues no key, refusing with 409 and the reason
  `key_issuance_unconfigured`, and `serve machine` answers the exchange
  503. It is not `machine.issuer` (`GARAM_MACHINE_ISSUER`), the message
  issuer, under whose name the same endpoint is also served
  ([ADR-0214](./adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)).
  - Which name that is follows from where the callers run. A
    deployment whose operators and control services all run in its
    cluster may use the machine Service's cluster name. One that
    expects a caller outside the cluster needs a name reachable from
    there, such as a TLS-passthrough route. Where `machine.issuer` is
    that name, the token URL may stay the cluster name: a registration
    answers the issuer's token endpoint where the two hosts differ.
  - The `machine.issuer` host, port included, must route to the machine
    listener with its TLS intact, be on the listener's certificate, and
    be reachable by every connector that registers, in-cluster ones
    included, where it differs from the token URL's host.

- Place each controller/control-service private key in its own
  owner-only file via the deployment's secret mechanism, never in
  source, an environment, image or bot/adapter/workspace mount.
  Garam keeps public verification material only; generation/download
  expose the key once as ADR-0102 §Operator identity and custody states.
- Declare one external/admin writer for the stable PEM, never a
  competing writer. Atomic replacement
  and reload per exchange use `kid` from that same key snapshot.
  Operator owns the exact owner-UID/0600 copy/mount mechanism; raw
  projection or `fsGroup` alone meets neither proof. Token refresh
  stays separate from supplying the private key.
- Install the key and pinned server root before startup. Ordinary
  access refresh uses fresh short assertions and never rotates the
  private key. Planned key rotation installs and proves a successor
  before withdrawing the old one; lost/compromised issuance replaces
  immediately with no overlap. garam enforces the 24-hour maximum
  planned overlap and next-request revocation
  ([operators.md](./operators.md) §Issued PEM identity).
- Retain `server-root.pem` for adapter TLS and Sherlock's issuer-fetch
  `keys-ca-file`, moving consumer and mount atomically if their paths
  change. No caller presents a client certificate, and server
  hostname/root verification and fetch trust stay. The message issuer
  remains stable and is not the OAuth token endpoint audience.
- A direct runtime can enroll without provisioning a Kubernetes Pod
  or Docker generation. Its one-bot connector still supplies current
  scoped API access and writer/lifecycle fencing; a member's PC is
  such a host (ADR-0315), and garam ships no runner for it (ADR-0328).
- Garam accepts an Operator by its key alone; the certificate, the
  shared-secret cohort and the enrollment token are gone
  ([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md),
  [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)),
  so a deployment issues each Operator identity a key before it runs.
  No Operator compatibility switch is authorized. gitops#14 and
  infra#331 remain owner gates.
- Message signing still seals private keys under the key-encryption
  key, unless the deployment holds them in Transit
  (§A Transit provider for message signing keys). The retired
  per-organization certificate authorities never authorize removing
  that key, message trust roots or signing rows.

The existing plan,
`docs/plans/2026-10-09-machine-identity-migration.md`, names sequence
and evidence; this decision authorizes no deployment or destruction.

## What the binary enforces about key material

The rule is [ADR-0015](./adr/0015-operator-identity.md)'s and is not a
preference: key material reaches a process as a file readable only by
its owner, with the reading process running as that owner.

**Which owner that is, the Pod decides.** `runAsUser` sets the UID the
process runs as, and the image's `USER` does not decide it: garam's
image declares `USER garam` (uid 10001, `deploy/local/Dockerfile`),
which is a default a Pod overrides rather than a value a key file must
be owned by. #644 measured it: `garam adapter` ran as 65532, a bot
operator's user and not garam's own, against a key file owned by 65532,
and `platform/internal/keyfile` accepted it — what the rule constrains
is that the two agree, not that either is garam's.

**It is enforced, not requested.** `platform/internal/keyfile` refuses a
key file when any group or other permission bit is set, and separately
when its owner is not the process's own UID, and every key file a
process reads at startup goes through it: the key-encryption key and the
machine listener's own TLS key (`platform/internal/cli/machine.go`), and
the key that signs the platform's calls to the policy service
(`platform/internal/signer`, read when `GARAM_POLICY_ADDR` is set), and
the policy service's own TLS key (`POLICY_TLS_KEY_FILE`, ADR-0015), so
either refusal stops the start of that process. Plain Kubernetes Secret
projection satisfies neither half — a projected file is root-owned, and
`fsGroup` changes the group owner rather than the user owner (read
2026-08-25; this repository pins no Kubernetes version). Relaxing the
check to fit plain projection is not an option; the arrival shape the
chart renders is what the rule requires.

Two qualifications:

- **The `GARAM_MACHINE_TLS_CERT_FILE` and `GARAM_MACHINE_TLS_KEY_FILE`
  pair is re-read on every handshake**
  (`platform/internal/keyfile/pair.go`), so a replaced pair is presented
  on the next connection with nothing restarted
  ([ADR-0040](./adr/0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)).
  Two obligations follow, and a deployment that meets neither has
  rotation only on a restart:
  - **Replace the pair atomically.** A reader that opens a half-written
    file refuses the handshake. Writing beside the file and renaming
    over it leaves no such moment; writing in place does.
  - **Keep the file the process opens current.** The arrival shape
    copies the projected Secret once, at pod start, so a pair replaced
    afterwards reaches the projected volume and not the copy the process
    reads. Whatever refreshes that copy must satisfy the arrival rule
    for the key on every refresh, not only the first.
- **There is no client CA bundle, and creating one is forbidden.** The
  machine listener asks for no client certificate and authenticates
  every caller by a token, read on every request
  (`platform/internal/machine/listener.go`,
  [ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md),
  [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)),
  so a bundle would verify nothing. There is nothing to mount and
  nothing to rotate for it: what the workload mounts is its own
  certificate and key, the
  garam server root `GARAM_MACHINE_SERVER_ROOT_FILE` names, and the
  key-encryption key — four files, and none of them a bundle of client
  authorities.

## The key-encryption key cannot be regenerated

**The key-encryption key — the bytes in the file `GARAM_CA_KEY_FILE`
names, not the path — cannot be regenerated.** It seals the keys garam
signs messages with
([ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)),
each under the key present when it was created, and the sealed bytes
open only under that same key: a different one is refused by the
identifier of the key it needs rather than read as corruption
(`platform/internal/ca/sealer.go`). Rotation is not built and not
designed — the identifier is what would make it possible later, and
nothing performs it ([ADR-0016](./adr/0016-ca-key-custody.md)) — so
there is no path from one key to another. Under a different
key-encryption key the signing key does not open, and every claim
answers 500 naming that key in the listener's log. A signing key is
replaceable: `garam retire-message-signing-key <kid>` withdraws it, and
the next hand-out signs under a new key sealed by the key present. A
verifier holding the published set as a file refuses the new key's
signatures until the file is replaced. A deployment that configures the
Transit provider below stops sealing new message keys under it; the keys
already sealed stay sealed under it.

It held sealed the private key of every organization's certificate
authority an earlier release created, until
[ADR-0121](./adr/0121-garam-drops-the-retired-certificate-authorities-and-the-deletion-preview-stops-naming-one.md)
dropped their table; a dump taken before that carries them, and they
open under no other key.

Nothing detects the substitution at start: the arrival checks above
pass on any well-formed key, and nothing compares it against what the
database already holds (`platform/internal/cli/machine.go`). The wrong
key starts cleanly and fails at the first claim it signs.

The obligation that follows, in the form a deployment can act on:

- **Created once, never replaced.** A re-run of whatever supplies the
  key must be a no-op that keeps what already exists, never a
  regeneration.
- **It must survive the cluster.** A key that exists only as something
  the cluster generated is lost with the cluster, and every key sealed
  under it is lost with it.
- **Where it lives is the cluster owner's decision.** garam requires
  the two properties above and names no store; choosing one is not
  this contract's to do.
- **Whatever reads it into the cluster grants to the machine
  listener's own subject.** Scope that grant to the account
  `serve machine` runs as, never to one every pod in the namespace
  presents. The chart names that account from
  `machine.serviceAccount.name` and composes nothing, so the name the
  grant is written against and the name the deployment sets are one name
  it holds in both places
  ([ADR-0043](./adr/0043-a-workloads-account-is-named-by-a-value-and-the-chart-creates-none-by-default.md)).
  The arrival checks above read a file's owner and its mode; which
  workload opened it is not something they can tell.

**Part of that obligation has been exercised, once.** A drill on
2026-08-25 dumped one organization's `certificate_authorities` row from
`garam-dev` and restored it into a scratch database: the restored row's
`certificate` and `sealed_key` were byte-identical to the live row's,
and `issue-certificate` run against the copy issued an operator
certificate (recorded on #486). That the command read the restored row
rather than the live one was shown and not assumed — with the copy's
sealed key overwritten the same command refused, naming the key the
corrupted row then needed, while the live row was unchanged throughout.
So a sealed authority that had been through a dump and a restore opened
under the same key and signed. That is one leg of a restore and
not a restore of a deployment; it says nothing about recovering one.
Four limits are the distance between the two:

- **The key was never restored.** It was present throughout, arriving
  as it always does. The half whose loss has no remedy is the half the
  drill left alone.
- **The live authority was never touched.** The drill ran against an
  isolated copy of one row, and the overwrite above was applied to that
  copy alone. The record names the copy as a second database and does
  not say whether it sat on separate infrastructure.
- **Nothing takes the dump.** It was taken by hand for the drill, so
  the state was shown to survive a restore rather than shown to be
  backed up, and what a real restore would draw on does not exist yet.
- **One authority, one cluster, one key.** Whether a restore holds
  across a key rotation is untested, and untestable while rotation is
  neither built nor designed.

**The machine listener's certificate and key do not carry this
property, and they are not free of obligations either.**
`GARAM_MACHINE_TLS_CERT_FILE` and `GARAM_MACHINE_TLS_KEY_FILE` — the
pair `machine.keyMaterial` names in the chart — seal nothing: they are
the listener's own pair, read for the TLS handshake and nothing else
(`platform/internal/cli/machine.go`,
`platform/internal/machine/listener.go`). Replacing them loses nothing,
and the constraint above is the key-encryption key's alone. What binds
instead is who signs them
([ADR-0040](./adr/0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)):

- **One certificate authority signs that pair and signs nothing else.**
  garam never holds its key — the process holds the pair it signed and
  its certificate, and no more. cert-manager issuing from an issuer
  dedicated to this listener satisfies this; an issuer that also signs
  other workloads does not, because what it signs is what every caller
  trusts garam by.
- **That authority's certificate is `GARAM_MACHINE_SERVER_ROOT_FILE`,
  and garam hands it beside every credential it issues**
  (`serverRootPem` in the bot-token mint answer, garam's
  `api/machine.yaml`). It is public, it is
  read once at startup, and it must be the root the pair above chains to
  — a mismatch reaches every caller and works for none. A deployment
  writing an adapter's files takes that same `serverRootPem` for
  `GARAM_ADAPTER_SERVER_ROOT_FILE` ([adapter.md](./adapter.md)).
- **Renewing that authority's certificate keeps its key and subject,
  and every pin survives it**
  ([ADR-0199](./adr/0199-a-pin-of-garams-server-root-survives-the-roots-renewal-when-the-renewal-keeps-the-key-and-a-new-key-is-a-replacement.md)).
  Issue the renewed certificate from the key the root already has,
  and have it reach every holder before the certificate it renews
  expires. A connector's root file may hold both certificates; it
  accepts a chain to any of them and reads the file for each
  verification, so a file replaced under it is the next connection's
  root. garam hands a connector no renewed root in any answer: the
  bot-token exchange carries none.
- **Replacing that authority with a new key invalidates the root every
  caller already holds**, and garam reads it once, so it is a restart,
  with every holder's copy replaced, rather than a rotation. Add the
  new certificate to every connector's root file first, then move the
  listener's issuer, then remove the old one. Nothing in garam
  schedules it; it should outlive the certificates it signs by years.
- **An operator needs that root before it calls.** The root is what the
  operator verifies garam by on its first exchange, so it reaches the
  operator's cluster ahead of the operator's key — one public file per
  deployment rather than one per operator. **An exchange made without
  verifying garam against it hands the operator's assertion to whoever
  answered.**
- **Registering the operator comes first.** An owner or an admin of the
  organization registers the operator over the browser API
  (`POST /v1/orgs/{org}/operators`), under the identifier its GRN carries
  ([ADR-0045](./adr/0045-an-organization-registers-an-operator.md)),
  and its key is issued on that record
  ([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)).
  Nothing registers one automatically — no listener, no migration, and
  no command.
- **An operator with no registration does not authenticate.** The
  machine listener reads the record on every request, so the
  registration is a precondition for the operator's token rather than a
  separate tidiness
  ([ADR-0070](./adr/0070-an-organization-deletes-an-operator-and-the-record-it-withdraws-is-what-that-operator-authenticated-on.md)).

## A Transit provider for message signing keys

A deployment that sets `GARAM_TRANSIT_SIGNING_KEY` holds every message
signing key `garam serve machine` creates from then on in an OpenBao or
Vault Transit key
([ADR-0104](./adr/0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md),
`platform/internal/message/transit`); one that does not
seals them under the key-encryption key, and one that sets part of how
Transit is reached does not start. The chart's `machine.transit`
values render the variables, and `deploy/charts/garam/README.md`
§Message signing keys in OpenBao Transit is authoritative for them. The
deployment supplies:

- **OpenBao over `https`**, under a certificate the root in
  `GARAM_TRANSIT_CA_FILE` verifies. No other scheme is accepted, the
  system roots are not consulted, and a redirect is not followed.
- **One `ecdsa-p256` Transit key** the deployment creates, which garam
  never creates, configures or deletes; garam refuses a key of another
  type. It stays non-exportable, is not deleted while a key row names
  it, and its `min_encryption_version` is never raised past a version
  the published set holds as signing or next — that version would stop
  signing.
- **An ACL policy of two paths on that key**: `update` on
  `<mount>/keys/<key>/rotate` and `<mount>/sign/<key>`, the two garam
  calls; it reads the public half from `rotate`'s answer and never
  reads the key, as ADR-0104's erratum of 2026-10-18 records.
  `platform/tests/integration/transit_signing_test.go` runs it under a
  token holding those two and nothing else.
- **One of two ways to give garam the OpenBao token**, never both:
  - **A token file**, `GARAM_TRANSIT_TOKEN_FILE`, owner-only and owned
    by the process's UID: it is read through
    `platform/internal/keyfile` like every key file above, but on every
    call rather than at start, so a renewed token takes effect on the
    next call and a file not yet written fails a claim rather than the
    start. garam logs in with nothing, so the auth role binding the
    machine workload's account to the policy, and whatever writes and
    renews the file, are the deployment's.
  - **A workload identity file**, `GARAM_TRANSIT_IDENTITY_FILE`, for a
    deployment with no process beside garam to write a token file, which
    the chart renders for `serve api` by default as a projected token of
    the pod's service account
    ([ADR-0152](./adr/0152-garam-may-log-in-to-openbao-with-a-workload-identity-file-beside-the-token-file.md)).
    garam logs in to OpenBao's JWT or Kubernetes auth method itself, at
    `GARAM_TRANSIT_AUTH_MOUNT` (default `jwt`) as
    `GARAM_TRANSIT_AUTH_ROLE`, which is required; holds the token it is
    given in memory alone; renews it with `renew-self` after two
    thirds of its lease inside the call that finds it due; and logs in
    again where renewal is refused or a call is answered 403 by a token
    that had served before. The file may be read by its owner and its
    group alone, is owned by the process's UID or by root (ADR-0379
    decision 11), is read once at start, so a start with it unreadable
    does not happen, and is read again at every login. The auth mount,
    its issuer and keys, and a role that binds the audience and grants
    the policy above and `auth/token/renew-self` (a role without it
    makes each lease end in a login) are the deployment's. The auth
    mount and role are refused beside a token file.

  In a cluster the kubelet writes and renews the identity file;
  elsewhere what does is the deployment's.
- **The namespace those are in**, `GARAM_TRANSIT_NAMESPACE`, where
  OpenBao has one: garam sends it with every login, renewal and call,
  and sends none where it is unset.

**What the binary does with it:** the published set is read from
Postgres and keeps being served while OpenBao is unreachable; a claim
garam cannot sign is refused as a server error with no attempt spent;
a key due that OpenBao does not make — unreachable, or refusing — waits
for the next read while the current key signs, and a refusal is logged
as an error; readiness does not report OpenBao, and the start
does not reach it. Turning the provider on announces a Transit key with
the full two-hour lead while the current sealed key goes on signing,
so the key-encryption key must still be present then — it is, because
`serve machine` does not start without it. Turning it off leaves the
current
Transit key unable to sign there: claims are refused until the sealed
key announced in its place begins two hours later, or at once after
`garam retire-message-signing-key` retires it.

## The Cowork's root key

What a Cowork page says, and what people and bots write to one another
([ADR-0425](./adr/0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)),
is sealed under a space key of its organization, and every space key is
wrapped by one root key
([ADR-0379](./adr/0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)).
`garam serve api` and `garam serve machine` do not start without one: a
Transit key, which is the only form the chart renders
(`deploy/charts/garam/README.md` §The Cowork root key in OpenBao
Transit), or in development the file `GARAM_COWORK_DEV_KEY_FILE` names.
Both name the same one, since each opens what the other sealed. What the
operator creates in OpenBao is
[deployment-needs.md](./deployment-needs.md) §Cowork root key.

- **Losing the root key loses every page and every message.** Neither
  the database nor garam holds a space key unwrapped, so the Transit
  key is backed up with OpenBao and is never deleted.
- **While OpenBao cannot be reached**, the spaces whose key a process
  has opened go on being read and written, since it keeps opened keys in
  memory. A process that started since, and a space it has not met,
  answer 503 and write nothing. Readiness does not report it, and the
  start does not reach it.
- **No command moves the space keys to another root.** One wrapped by
  the key file does not open under Transit, nor the reverse. The way
  between them is `garam cowork unseal` under the old root with every
  `serve api` stopped, an emptied `cowork_space_keys`, and a start under
  the new one.

## The message issuer is kept for the deployment's life

**`GARAM_MACHINE_ISSUER` names the deployment to every verifier, and a
changed value is a different issuer.** `garam serve machine` refuses to
start without one, and refuses anything but an https URL in one
spelling — a lowercase host, no empty port, no path and no trailing
slash (`platform/internal/message/signing.go`, `ParseIssuer`), because a
verifier compares it byte for byte
([ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)).
**It is an identity, not an address.** It need not resolve or be
reachable, and a verifier fetches the key set from a `keys-url` of its
own, which is where it reaches the machine listener; so it asks for
nothing to be published. What the binary cannot check is that the
value stays the same: a verifier configured with the old one refuses
every message signed under the new one. So a deployment picks a
stable name it owns once, rather than the cluster's DNS, so that
moving or exposing the listener never changes it, and keeps it; the
dev cluster's is `https://machine.dev.garam.sh`. The chart renders it
from `machine.issuer`
(`deploy/charts/garam/README.md` §Values a deployment must supply).

**An Operator's runtime trusts the same string.** On a cluster the
bot's runtime names garam in its configuration's `issuers` entry by
an exact `iss` (Sherlock v0.4.0, `docs/architecture/gateway.md`
§Signed messages), which garamsh/garam-agent-operator renders from its
`--garam-issuer`, and that value must equal this chart's
`machine.issuer` byte for byte.
Nothing checks the two against each other: a mismatch on either reads
as 403 `signature rejected: issuer` on every message once the adapter's
`GARAM_ADAPTER_SIGN_MESSAGES` is on, and not as an error at start
(`adapter.md` §Stable identifiers and the outbox).

## The identity issuer is off until it is named

**`GARAM_IDENTITY_ISSUER` turns garam's OIDC issuer on, and a changed
value is a different issuer**
([ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)).
`serve api` and `serve machine` serve the issuer's operations only
when this and the signing key are both set. The key is the one that
signs the policy feed, `GARAM_POLICY_SIGNING_KEY_FILE`: there is no
second signer. The issuer set with no key is logged and leaves the
issuer off.

**A second key is published only while the signing key is replaced**
([ADR-0334](./adr/0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md)).
`GARAM_IDENTITY_SECOND_KEY_FILE` names a key the issuer puts in its key
set beside the signing key and whose tokens it accepts, and
`GARAM_IDENTITY_SECOND_KEY_UNTIL`, an RFC 3339 time, is when that key
leaves the set and its tokens are refused. The file alone is the key
that signs next, published with no end; the time without the file, a
key equal to the signing key or a time that does not parse is refused
at start. A replacement is three deployments: the new key as the
second with no time; the new key as `GARAM_POLICY_SIGNING_KEY_FILE`
and the old as the second, until at least an hour (the longest a token
lives) and the verifiers' key cache past that deployment; then neither
second variable. The policy service fetches the same set from the `jwks_uri` of the
issuer's discovery document, which holds at most two keys, so it
follows each step with no deployment of its own.

The value is an https URL in one spelling: a lowercase host, no empty
port, the path `/api` and no trailing slash
(`platform/internal/identity/issuer.go`, `ParseIssuer`), because a
verifier compares it byte for byte against the `iss` of every token. It
is the address the browser listener answers at, since the discovery
document and the key set are fetched from it, and it is never
`GARAM_MACHINE_ISSUER`: `serve` refuses to start where the two are
equal, so that a token of one never verifies as the other.

**One issuer, so one `iss`.** The policy service trusts one issuer
([ADR-0138](./adr/0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md)),
so the feed's tokens carry `GARAM_POLICY_TOKEN_ISSUER` and the
issuer's carry `GARAM_IDENTITY_ISSUER`, and both set and different is
refused at start, before the signing key is read. Set only one, or set
both to the same value.

**`GARAM_IDENTITY_CLIENTS` registers the clients that sign in by the
authorization code** (garam ADR 0340). `serve api` reads it: a JSON
list of `{"id", "kind", "redirectUris"}`, where `kind` is `web`,
`native` or `chat`. Every client is public, so the list holds no secret and
none is ever added. A web client's redirect URIs are https, or http
on a `localhost` name for a development deployment, and match byte for
byte; a native client's are http on `127.0.0.1` or `[::1]` with a
path, and match on any port (RFC 8252). A `chat` client registers as a
web client does, and is refused at start where `SESSION_TTL` is 30 days
or more
([ADR-0460](./adr/0460-the-chat-with-a-pcs-bots-is-served-by-a-server-of-its-own-and-its-session-is-a-kind-that-only-the-remote-routes-read.md)),
and no chat session is opened from a sign-in that lasts that long. A
sign-out elsewhere is sent to `/auth/sign-out` at the origin of its
first redirect URI, and since a session does not say which client opened
it nor on which origin, a second `chat` client is refused at start, and
so is one whose redirect URIs have more than one origin. A
build from before the `chat` kind reads a chat session as a browser's,
so register a chat client in a deployment made after every instance
runs a build with the kind, and before going back to an earlier one run
the down migration, which ends the chat sessions.
An id twice, an unknown kind
or field, or a URI its kind cannot register is refused at start.
Unset registers none, and `/oauth/authorize` then refuses every
request as an unknown client.

**`garam chat` serves the chat's origin and opens no database**
(`platform/internal/chatweb`). It reads these, and is refused at start
without one it requires:

| Name | What it is |
|---|---|
| `GARAM_CHAT_ORIGIN` | the origin browsers reach it at, https but on a loopback host; required |
| `GARAM_CHAT_API_URL` | where it calls the API and the issuer; required |
| `GARAM_CHAT_CLIENT_ID` | its client of `GARAM_IDENTITY_CLIENTS`, of kind `chat`; `chat` where unset |
| `GARAM_CHAT_SIGN_IN_URL` | where a browser is sent after a sign-out, or a sign-in that did not hold; required |
| `GARAM_CHAT_FILES` | the directory of the chat's build, which holds an `index.html`; required |

It listens on `GARAM_HTTP_ADDR` and answers the probes and metrics on
`GARAM_METRICS_ADDR`, as `serve api` does. The client's redirect URI is
`GARAM_CHAT_ORIGIN` followed by `/auth/callback`. The API reads the
address of a person from `X-Forwarded-For`, which the server adds to,
so it is among the API's trusted proxies. The image `garam/chat` is the
server image holding the chat's build, and the chart runs it only where
`chat.enabled` is true, registering the chat's client with it.
`/privacy` and `/privacy/ko` on the chat's origin redirect to the same
path at the origin of `GARAM_CHAT_SIGN_IN_URL`, the site's.

**A release publishes the hashes of the chat's files, and they are
compared daily** (ADR-0460). `release.yml` builds the files a second
time from nothing, stops before any push where the two differ, and
attaches `chat-files.sha256` to the GitHub release. `chat-files.yml`
reads the origin the repository variable `CHAT_ORIGIN` names against
the lists of the last 30 releases, and fails where it serves none of
them or cannot be read. Where the variable is unset the run does
nothing.

**`GARAM_IDENTITY_SERVICE_KEYS_FILE` is the keys of the platform
apps.** It is a JSON object from an app slug (`codehub`) to
the JSON Web Key Set holding the public keys that app signs its client
assertions with: RSA keys, at most two per app so that one can be
replaced beside another. The `kid` is each key's RFC 7638 thumbprint.
The file holds no secret, so it needs no owner-only mode. It is read and
parsed at start, which refuses a file that does not parse, and again on
every authentication of an app read from it, so a change takes no restart and removing a
compromised key refuses it from the next request. A file that is gone
or no longer parses refuses the installations it would answer for as
unavailable, 503 `temporarily_unavailable`, and not as a bad client.
The earlier meaning, a map from audience, is gone.

**`GARAM_IDENTITY_SERVICE_JWKS_URLS` is where an app publishes the same
keys**
([ADR-0208](./adr/0208-a-platform-apps-public-keys-are-read-from-the-jwks-url-it-publishes-and-the-keys-file-stays-for-an-app-with-none.md)).
It is a JSON object from an app slug to an https URL, with no user
information or fragment, that answers a JSON Web Key Set (RFC 7517). A
slug named there is read from its URL and never from the file; a slug
that is not named is read from the file. `serve` refuses to start on a
value that does not parse and asks no URL at start.

- A set holds at most two public RSA keys of 2048 to 4096 bits. Each
  has a `kid` of its own, in the base64url alphabet, which an assertion
  names; it need not be the thumbprint. `alg` is `RS256` and `use` is
  `sig` where the key states them. A set with a key outside this is
  refused whole.
- A set is held for the `max-age` of the answer's `Cache-Control`,
  between one minute and one hour; with none, `no-cache` or `no-store`,
  one minute. An assertion naming a `kid` the held set lacks has it
  asked for again.
- One URL is asked at most once a minute by each `serve machine`
  process, whatever the reason and however it answered.
- A fetch that fails keeps the last set read, and is logged with the
  app's slug. It fails on anything but a 200 answering a set as above
  within 5 seconds and 64 KiB; a redirect is not followed. With no set
  read since start, the app's installations are refused as unavailable,
  503 `temporarily_unavailable`.
- A removed key is refused once the set is asked for again, so within
  an hour where the URL answers, and for as long as fetches fail it is
  still admitted. The file takes a removal on the next request.
  Restarting `serve machine` drops every held set.

Each platform app has one installation per organization,
`grn:<org>/iam/installation/<slug>`, written with the organization and
removed with it. An installation asks `serve machine`'s `/oauth/token`
for `policy` with an assertion its app's key signs, and is answered the
issuer's token for it of at most 300 seconds. The introspection URL an
assertion names as its `aud` is `GARAM_MACHINE_TOKEN_URL` with its
`/oauth/token` replaced by `/oauth/introspect`. An installation
introspects only tokens of the audience equal to its app's slug, and
only where its app's record says so. Each assertion is spent in the
database, so a second replica refuses what the first admitted.

**The machine listener keeps the private signing key.** The exchange
signs the installation's token in `serve machine`, so the process that
answers `/oauth/token` holds `GARAM_POLICY_SIGNING_KEY_FILE` as the
process that serves the issuer does. The key is the one the policy
feed already signs with, and a deployment that does not want it on
that listener leaves the issuer unset there: that exchange
then answers 503.

## The order of the policy service and the API

**The policy service goes first in an upgrade and last in a rollback**
([ADR-0411](./adr/0411-a-bot-reads-anothers-availability-by-what-it-may-read-of-that-bot-and-the-policy-service-is-moved-before-the-api.md)).
The API asks the policy service about actions on kinds of resource its
schema names, and an earlier schema refuses a question it does not know,
which the API reads as a denial. A newer policy service answers all an
earlier API asks.

| Moved first | Until the other is moved |
|---|---|
| the policy service, in an upgrade | nothing changes |
| the API, in an upgrade | a bot's mail to another bot is answered 404, and a bot's contacts leave out who it may send to |
| the API, in a rollback | nothing changes |
| the policy service, in a rollback | as the API first in an upgrade |

The chart rolls both out at once, so a deployment that cannot take that
answer for the length of a rollout moves the policy service's image in
an upgrade of its own.

**The platform is not rolled back past the trial's audit kind while
trials are held**
([ADR-0430](./adr/0430-the-policy-service-tries-an-unstored-policy-with-its-own-decision-path-and-records-the-trial-apart-from-denials.md)).
A platform that predates the kind fails an audit page that holds a
trial's record. For the same reason such a page can fail during the
rollout that brings the kind, while an earlier replica still serves; a
retry answered by a newer one succeeds.

## The migrate job

`migrate` applies all pending migrations and exits
(`platform/internal/cli/migrate.go`) and listens on nothing.
`policy migrate` is the policy service's own and runs against a database
of its own (ADR-0130): `policy serve` applies none, and the chart orders
its Job as it orders this one. What follows is `migrate`'s alone, read
from `platform/internal/cli/migrate.go`, and none of it is claimed here
for `policy migrate`.

- **It fails closed on a dirty database and never clears the flag
  itself.** A failed run leaves the database dirty, and every later run
  refuses with a message naming the recovery — read the failed run's
  log, fix the migration, force the version, run again
  (`platform/internal/cli/migrate.go`). The real error exists only in
  the first run's log, so a retry that deletes the previous Job destroys
  the evidence.
- Every migration this project ships is applied inside a transaction and
  leaves nothing behind when it fails
  (`platform/internal/cli/migrate.go`); one that cannot run
  transactionally would break that guarantee.
- **Concurrent runs are safe** by the driver's mechanism:
  golang-migrate's Postgres driver takes an advisory lock, so a second
  `migrate` waits and then finds nothing to do. That claim holds at
  `github.com/golang-migrate/migrate/v4` v4.20.1 (`go.mod`) and is
  checkable against the driver it pins.

## Termination

Every serve command installs a SIGTERM and SIGINT handler
(`platform/internal/cli/shutdown.go`, wired into
`platform/internal/cli/serve.go` and
`platform/internal/cli/machine.go`), and so does `adapter`
(`platform/internal/cli/delivery.go`), which stops claiming and exits 0.
What it was carrying goes with it: the pairings it held reach no disk,
their leases lapse, and garam hands those messages out again
([ADR-0018](./adr/0018-delivery-acknowledgement.md)). That is why it has
to outlive the bot beside it — a native sidecar rather than an
ordinary container — and why its own termination grace period is budget
on top of the bot's drain rather than shared with it. When it fires,
the listener closes at once, in-flight requests and RPCs finish within a
ten-second bound, and past it they are abandoned deliberately by the
process rather than by the kubelet's SIGKILL. The process then exits 0:
a requested shutdown is not an error, so a pod a rollout or a delete
terminates records `Completed`, not `Error` (#338 settled this; the
assertion is `platform/tests/e2e/shutdown_test.go`, which SIGTERMs the
built binary as each of the three serve processes and requires exit 0).

Both terminations exit 0, so which of the two happened is in the log and
nowhere else: one that reached the bound and dropped what was still in
flight writes a line at warn naming the bound, and one that finished
inside it writes none (#1064).

Under the chart, SIGTERM reaches a container only after its preStop
sleep, 15 s by default, during which the process serves as before while
the endpoints, the routes and the policy clients' DNS answers drop the
pod; the grace period is the sleep and 30 s
([ADR-0408](./adr/0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)).

The bound is the binary's, not the deployment's (`shutdownGrace` in
`platform/internal/cli/shutdown.go`), and nothing the process does at
shutdown outlasts it but one: where remote access is on, `serve api`
goes on for five seconds at most after its requests end, sending the
phone pushes it still holds
([ADR-0450](./adr/0450-garam-server-wakes-a-phone-by-one-push-port-and-keeps-its-token-as-that-phones-sessions.md)).
Under the chart a `terminationGracePeriodSeconds` below 25 seconds, the
15 s preStop sleep and those ten, truncates in-flight work, and below 30
it can truncate those pushes.

A request carries a bound of its own, thirty seconds to arrive, on the
browser-facing listener, the machine one and the two metrics ports
(`requestReadTimeout` in `platform/internal/cli/cli.go`, and on the
machine listener it covers the handshake read too). The machine
process's probe port carries no such bound, and it is reachable on a
Service the chart renders. It bounds reading rather than a handler — a watch stream
and a message claim both outlive it by design — so what it disconnects
is a client that has stopped sending, which would otherwise hold a
connection open until the shutdown bound above expired.

The browser-facing listener keeps no connection alive: it answers each
request with `Connection: close` and closes the connection after the
response (`apiServer` in `platform/internal/cli/serve.go`). The
console's `/api` rewrite reaches it through Next.js's proxy, whose
pooled sockets never time out and which ignores a server's `Keep-Alive`
hint. A request that reused a socket at the moment the listener closed
it for idleness was reset and answered 500 (#1428). A longer idle
timeout would only make that rarer, so the cost is one connection per
request on a cluster-local hop instead. The machine listener keeps its
connections alive.

## The PodSecurity level is the deployment's

The workloads the chart renders are written to satisfy PodSecurity
`restricted`, and the chart renders no namespace — so the level itself
is set where the namespace is created, which is the deployment's. A
cluster enforcing `baseline`, or enforcing nothing, admits them equally:
the fields the level reads narrow what a pod asks for and require
nothing of the cluster in return.

Nothing in this repository asks an apiserver whether that holds. The
render is checked here and the admission is not, so a deployment
declaring the level is what turns the sentence above into a result. The
one measurement behind it was made on a cluster this repository does not
own, against the render rather than against what runs there (#636).

A deployment writing its own manifests rather than installing the chart
needs one fact neither image carries: **`runAsNonRoot` is not implied by
the user an image declares.** Both images declare that user by name, and
the kubelet resolves the image's own user only when no numeric
`runAsUser` is set — a name it cannot read as a number is refused at
container start rather than at admission. A manifest that asserts
`runAsNonRoot` supplies the numeric UID with it.

## Replicas, spreading and rollout

**Built.** This section describes what
[ADR-0178](./adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
decides (#2015). The chart renders it: two replicas, the budget, the
spread and the rolling update, and the headless policy Service
(#2022). The policy client is in the code (#2020): keepalive,
`round_robin` over the Service's addresses, and one retry of the
read-only decision calls on `UNAVAILABLE`. The pool setting is in
the code too (#2021): `idle_in_transaction_session_timeout` of 60 s on
every connection of `openPool`.

- **A replaced pod serves until nothing sends to it.** Every workload
  sleeps in preStop, and the policy client resolves the policy
  Service's name again within 5 s of losing a connection rather than
  grpc-go's 30 s
  ([ADR-0408](./adr/0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)).
  A decision that reaches no pod still fails and is a refusal.
- **The database is the coordinator.** No leader election exists, and
  none is needed: the feed pass, the message claim, the signing-key
  rotation, the policy denial cap and the policy writes each serialize
  in the database by a row lock, an advisory lock or a guard on a
  stored sequence, so a second replica of `serve api`, `serve machine`
  or the policy service does not diverge from the first. A loop added
  later must join that coordination.
- **Two replicas per workload, spread across Nodes**, each behind a
  PodDisruptionBudget of `maxUnavailable: 1`, rolling with
  `RollingUpdate`, `maxUnavailable: 0`, `maxSurge: 1`. The values
  belong to the chart. The one upgrade of the api that begins the
  Cowork's sealing recreates instead, by `api.recreate`: the release
  before it must not run beside it
  ([deployment-needs.md](./deployment-needs.md) §Cowork root key).
- **Version skew.** Two releases run together during a rollout, so
  what replicas share (outbox mark kinds, claim SQL, lock keys,
  signing rows, the policy protobuf) must stay readable by the
  previous release for one release. Review holds it; nothing detects it.
- **What a deployment still owes.** At least two schedulable Nodes; a
  database `max_connections` that fits two of each workload.
- **Limiters are per replica, and keyed on the connection's peer.**
  The operator key and exchange bounds, and a connected cluster's
  registration and rotation bounds, are per process, so at the
  balancer they are N times with N replicas. A per-address bound reads
  the TCP peer of the machine listener's connection
  (`platform/internal/machineapi/oauth.go` §sourceOf), or, for a peer
  listed in `GARAM_MACHINE_TRUSTED_PROXIES`, the source address of the
  PROXY protocol header that peer must open with
  ([ADR-0200](./adr/0200-the-machine-listener-reads-a-clients-address-from-a-proxy-protocol-header-only-from-configured-proxies-and-labels-an-exchange-by-the-subject-it-issued-to.md));
  garam reads no forwarded HTTP header. Behind an L4 balancer that
  rewrites the source and sends no PROXY header, every caller is one
  address, so the instance registration bound
  (`GARAM_INSTANCE_REGISTRATION_LIMIT`) is shared by every connector a
  replica serves. The cluster and the operator exchanges each keep
  their own per-address budget, so one address gets both.
- **Not changed by replicas:** a lost replica's queued policy denials
  are lost and counted, a Watcher count over-reports for up to 45 s,
  and per-replica metrics are summed by the deployment.

## Turning on an organization's botInternet

Only `serve machine` lays the setting over what a connector is given
([organizations.md](./organizations.md) §How far an organization's
cluster bots go).

- **Set `listed` after `serve machine` has been replaced.** A pod of an
  earlier release hands a declaration out without the setting, and a
  connector that read its answer keeps it until the declaration changes.
- **After a rollback and a return, restart each connector.** The earlier
  release handed declarations out without the setting, and a connector
  that reads on from its cursor is not sent them again. A restarted one
  reads the full set.

## Releasing the declarations of interface 1 release 0.18.0

`000238_bot_declarations_018.up.sql` rewrites every live declaration to
a shape an earlier connector cannot read
([clusters.md](./clusters.md)).

- **Replace the connectors first, then garam-server**, once their
  reports name release 0.18.0.
- **The migration stops, naming what stops it:** an instance that
  reported an earlier release within 30 days (update its connector; one
  silent for longer, or that never reported, is rewritten), a live
  `WorkspaceClass` or `BotPool`, a declaration of an organization being
  deleted, and a live service with no `scope`. The earlier server knows
  no `scope`, so take such a service out of the declaration rather than
  give it one.
- **A stop leaves the database dirty.** Force the version to 237, then
  run the job again (§The migrate job).
- **While the job has run and earlier pods still serve,** their reads of
  a declaration answer 500, and go on doing so while the new pods fail
  to start.
- **To go back, run the down migration before the earlier image,** then
  put the earlier connectors back. Sizes given since are lost, and so
  is each service's scope: the migration stops at a live declaration
  with such a service when it is run again.

## Not established

Answers a consumer asked for that the source does not establish. Stated
here so they are not guessed, and so the chart does not offer a value
that would assert one:

- **Read-only root filesystem.** Not established for either image. What
  is checkable: the code under `platform/internal/` that writes a file
  is the adapter's outbox (`platform/internal/delivery/outbox.go`),
  which no serve process runs, so the three serve processes need no writable path. What
  the web runtime writes, if anything, is unverified — so the
  `securityContext` field is the deployment's to set either way.
- **Worst-case time from start to `/readyz` answering ok.** Not
  established; nothing in the source bounds startup. A slow start
  reading as a failed deploy is a function of the deployment's probe
  configuration.
- **Whether the adapter answers a probe.** It answers none: it has no
  listener, and [ADR-0021](./adr/0021-liveness-and-readiness.md) decides
  the probes for the three serve processes rather than for a process
  that only dials out. Whether a sidecar beside a bot owes one, and
  what it would report, is undecided.
- **Resource requests and limits.** No figure is published for any
  process and none has been measured. The figures are the deployment's
  to pick, and to record as picked rather than measured, so a later
  reader does not take them for garam's. Setting none is not neutral: a
  pod no container of which requests either resource is `BestEffort` —
  Kubernetes' own classification, which `kubectl describe pod` reports
  as `QoS Class` — and the kubelet evicts `BestEffort` first under node
  pressure (read 2026-08-25; this repository pins no Kubernetes
  version).
- **A resource floor.** No minimum below which a process fails is known.
- **Whether a final release's images are its candidate's.** Today they
  are not: `release.yml` builds each tag's images, so `X.Y.Z` and
  `X.Y.Z-rc.N` differ in digest at one commit.
  [ADR-0391](./adr/0391-a-final-release-is-the-last-candidates-images-under-a-second-tag.md)
  proposes promoting the candidate's digests and is not decided.

## Decisions this rests on

- [ADR-0003](./adr/0003-single-cli-topology.md) — one binary, the engine
  reached over plaintext gRPC inside the trust boundary
- [ADR-0009](./adr/0009-web-frontend.md) — the web app and its `/api/*`
  rewrite
- [ADR-0014](./adr/0014-agent-authentication.md) — a listener of its
  own for machine callers
- [ADR-0015](./adr/0015-operator-identity.md) — key material travels as
  files, never the environment
- [ADR-0045](./adr/0045-an-organization-registers-an-operator.md) — an
  organization registers an operator, which no command does for it
- [ADR-0070](./adr/0070-an-organization-deletes-an-operator-and-the-record-it-withdraws-is-what-that-operator-authenticated-on.md)
  — the record is what an operator's token authenticates on, so
  deleting it stops the operator and an unregistered one never starts
- [ADR-0016](./adr/0016-ca-key-custody.md) — the key-encryption key,
  which cannot be regenerated
- [ADR-0017](./adr/0017-machine-process.md) — three serve processes from
  one image
- [ADR-0018](./adr/0018-delivery-acknowledgement.md) — the adapter
  completes on the turn-end event and holds its pairing in memory
- [ADR-0021](./adr/0021-liveness-and-readiness.md) — the two probes on a
  credential-free port
- [ADR-0023](./adr/0023-web-probes.md) — the web app answers the same
  two
- [ADR-0029](./adr/0029-readiness-reports-what-a-replica-cannot-serve-without.md)
  — readiness reports what a replica cannot serve without
- [ADR-0039](./adr/0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)
  — where the images are published and what triggers a release; the
  names and the number of images are superseded by ADR-0134, and the
  release tag's form until launch by ADR-0157
- [ADR-0181](./adr/0181-a-release-publishes-the-chart-as-an-oci-artifact-under-the-release-version-and-a-consumer-pins-it-by-digest.md)
  — a release publishes the chart as an OCI artifact under the
  release version, and a consumer pins it by digest
- [ADR-0071](./adr/0071-a-development-image-shares-the-release-repository-and-its-tag-says-it-is-not-a-release.md)
  — a development build is told apart by its tag, which this
  repository refuses to make a release version
- [ADR-0157](./adr/0157-until-launch-a-release-is-v0-1-0-dev-n-or-v0-1-0-rc-n-and-no-development-build-takes-those-tags.md)
  — until launch a release is `v0.1.0-dev.N`, `v0.1.0-rc.N` or
  `v0.1.0`, and no development build takes those tags; the forms are
  superseded in part by ADR-0397, itself superseded by ADR-0432
- [ADR-0432](./adr/0432-a-release-is-vh-m-l-most-releases-raise-l-and-only-the-highest-is-latest.md)
  — a release is `vH.M.L` or its `-dev.N` or `-rc.N`, only the highest
  is latest, and no development build takes those tags
- [ADR-0134](./adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md)
  — each image has one repository named `<publishing
  repository>/<image>`, and its tag says what a build is
- [ADR-0097](./adr/0097-development-images-live-under-garam-dev-and-garam-holds-releases-only.md)
  — a development build lived under `garam-dev/`; superseded by
  ADR-0134, and the test image alone is still there
- [ADR-0092](./adr/0092-a-test-image-is-published-to-ghcr-from-dev-and-no-release-carries-it.md)
  — the test image is published outside the release repositories,
  and no deployment runs it; its registry, its commit tag and its
  publishing from `dev` are superseded by ADR-0093
- [ADR-0093](./adr/0093-an-operator-pushes-the-test-image-to-the-accounts-ecr.md)
  — an operator pushes the test image to its repository, no workflow
  holds a credential for it, and its retention is that repository's
  own policy; the registry is the configured OCI registry, not the
  ECR account it named ([ADR-0232](./adr/0232-images-and-charts-are-published-to-the-oci-registry-the-deployment-configures-and-no-address-or-cloud-account-is-written-in-the-repository.md))
- [ADR-0040](./adr/0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)
  — the listener presents one certificate signed by a garam server
  authority the deployment holds, every caller pins that root, and a
  replaced pair is served without a restart (superseding ADR-0037)
- [ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)
  — the chart describes the deployment and this document keeps what a
  chart cannot carry; it supersedes ADR-0020
- [ADR-0057](./adr/0057-a-template-edit-moves-the-chart-version-and-a-reviewer-is-what-checks-it.md)
  — which change to the chart moves `Chart.yaml`'s `version`, and that a
  reviewer rather than a check is what holds it
- [ADR-0043](./adr/0043-a-workloads-account-is-named-by-a-value-and-the-chart-creates-none-by-default.md)
  — a workload's account is named by a value the deployment sets, which
  is the subject a role is scoped to
- [ADR-0058](./adr/0058-a-responsibility-document-routes-to-the-artifact-that-enforces-a-rule.md)
  — state a working artifact carries and enforces stays there, and the
  document that owns the concern names what it hands over
- [ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)
  — garam signs every message it hands out under keys the
  key-encryption key seals, and names itself by an issuer the
  deployment keeps for its life
- [ADR-0104](./adr/0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)
  — a deployment may hold its message signing keys in an OpenBao
  Transit key it supplies, and the authorities stay on the
  key-encryption key
- [ADR-0379](./adr/0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
  — the Cowork is sealed under space keys one root key wraps, an outage
  refuses, the chart takes no root but a Transit key, and garam logs in
  to OpenBao with its pod's identity
- [ADR-0152](./adr/0152-garam-may-log-in-to-openbao-with-a-workload-identity-file-beside-the-token-file.md)
  — garam may hold the Transit token by logging in to OpenBao's JWT auth
  method with a workload identity file, beside the token file
- [ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)
  — every machine caller authenticates with a garam-issued credential
  and short-lived tokens over server TLS
- [ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)
  — an Operator enters by a key alone, so a deployment issues it one
  before it runs
- [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)
  — the certificate path goes, and the sealed authority rows and the
  key-encryption key stay
- [ADR-0408](./adr/0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)
  — a replaced pod serves until nothing sends to it, and a policy
  client resolves again within seconds
- [ADR-0178](./adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
  — every workload runs two replicas spread across Nodes, the database
  stays the coordinator, and an upgrade rolls (proposed, not built)
