# policy

The policy service's Cargo workspace (ADR-0130, ADR-0137, ADR-0138,
ADR-0140). It decides over its own stores and authenticates its callers,
and an owner writes its entities over `ApplyEntityChanges`. The local
stack runs its image with no profile, and the api delivers entities to
it through `garam policy-feed` (#1689, #1888).

- `proto/garam/policy/v1/` — the gRPC contract in AuthZEN's shape.
- `schema/<service>.cedarschema` — a service's manifest (ADR-0143):
  one namespace, `Iam` or `Codehub`, annotated with
  `@service` on the namespace and `@grn` and `@caller` on each entity
  type. Together they
  are the entity types, actions and attributes a decision can name, and
  a type or an action is named by its qualified form,
  `Iam::Org` and `iam:org.read`. `make -C policy gen` writes
  `lib/grn/catalogue_gen.go` from them, and `make -C policy check-gen`
  fails, naming what disagrees, when the committed catalogue is stale,
  a manifest breaks a rule every manifest holds, an `@caller` is
  neither `none` nor a `Caller`, a `Caller` is named by no manifest, or
  an audience of the platform names no manifest service and is not
  `policy`.
- `system-policies/` — the system tier: tenant isolation and its one
  exception, a bot's sending, the sending of an installation whose
  app holds it (`installation-message-send`), the hosting of bots by an
  installation whose app holds it (`installation-bot-host`), a hosted
  operator's ten delegated operations (`operator-<type>-<verb>`), and
  the role templates. One policy per file, and the file's stem is the
  id a decision's reasons name. Their tests sit in
  `crates/decision/tests/`.
- `migrations/` — the service's own database.
- `crates/decision/` — decides a request against the system tier, an
  organization's policies and the entities they read, and declares the
  ports it reads them through.
- `crates/grant/` — role links, guardrails and `permit`s:
  schema-validated writes, append-only versions, and the reads of a
  policy and of an organization's policies.
- `crates/audit/` — the record of every policy write and every denial
  (ADR-0148): a write is recorded in the transaction that makes it, a
  denial collapses with its hour's identical ones and an organization
  keeps at most 10,000 live ones, and a denial is removed 90 days after
  it was last made, by an hourly sweep and by the read. A denial is
  queued and recorded off the answering path. `grant` records
  its writes through it, and `ListAuditRecords` and `ListAccess` read
  them for the platform on `iam:audit.read`. `ExportAuditRecords`, and
  `ExportPolicies` for the policies, answer the platform itself all that
  an organization has, for the file of its data (ADR-0479).
- `crates/entity/` — the containment and membership decisions read, and
  the sequenced write owners reach it by.
- `crates/access-report/` — the policies naming a subject or a resource.
- `crates/server/` — the binary, `policy`. `policy serve` serves the
  contract and AuthZEN's HTTP binding, authenticates callers and joins
  the adapters to the ports,
  reading `POLICY_ADDR`, `POLICY_HEALTH_ADDR`, `POLICY_DATABASE_URL`,
  `POLICY_TOKEN_ISSUER`, optionally `POLICY_TOKEN_ISSUER_CA_FILE` and
  `POLICY_TOKEN_ISSUER_FETCH_URL`, optionally `POLICY_OUTSIDE_SERVICES_FILE`,
  `POLICY_TLS_CERT_FILE` and `POLICY_TLS_KEY_FILE`. The issuer's keys
  are fetched from the `jwks_uri` of its discovery document, over
  https, or http where the issuer's host is `localhost`, `127.0.0.1`,
  `::1` or ends in `.localhost`, as a development stack's is; a fetch
  URL says where the discovery is read when the issuer's name is a
  browser's address. `policy migrate` applies the migrations and
  exits, reading `POLICY_DATABASE_URL`. `policy probe <url>` is what a
  healthcheck runs on an image with no shell.

## Callers

- **An outside service is a caller too, by registration** (ADR-0348).
  `POLICY_OUTSIDE_SERVICES_FILE` is a JSON list of `{sub, service, org,
  namespaces}`: the `sub` the issuer's client-credentials token for
  that service carries, the one manifest service it asks about
  (`sandbox`), the slug of its organization and the namespaces of that
  organization's resources. It asks `<service>:` actions about
  resources `<namespace>/<name>` of those namespaces and nothing else,
  reads and writes no entity, and its caller and resource are decided
  as `grn:<org>/<service>/caller/<name>` and
  `grn:<org>/<service>/sandbox/<namespace>.<name>`. A `sub` of the
  closed list, a service of it or `iam`, a namespace shared by two
  organizations or a field not named here stops the service at start.

- **A caller is a service this list names, read from its token's
  `sub`.** Any other `sub` is refused with `PERMISSION_DENIED`, however
  well its token verifies. `Caller` in `crates/server/src/caller.rs` is
  that list. Which types a caller writes is read from the manifests'
  `@caller` annotations, and a test holds each to that list: every
  entity type names a `Caller`'s name, or `none`.
- **A `sub` names a caller in one of two forms.** The platform is the
  bare `platform`. Any other caller is an installation's GRN,
  `grn:<org>/iam/installation/<name>`, where `<name>` is the caller's
  name in the table and `<org>` a slug other than `root`: the caller is
  then bound to that organization. The bare name of a bound caller, an
  installation named `platform`, a GRN of another service or type, and a
  name outside the list are each an unknown caller.

| `sub` | Writes | Asks |
|-------|--------|------|
| `platform` | the types whose `@caller` is `platform`: `Iam::Org`, `Iam::OrgMembers`, `Iam::Team`, `Iam::Project`, `Iam::User`, `Iam::Bot`, `Iam::Operator` | anything |
| `grn:<org>/iam/installation/codehub` | the types whose `@caller` is `codehub`: `Codehub::Repo`, into `<org>` alone | `codehub:` actions on resources of `<org>` |

- **No caller writes the rest.** `@caller("none")` holds `Iam::Policy`.
- **A caller bound to an organization writes only into it.** Every
  entity of its `ApplyEntityChanges` is of a type it owns, has a GRN
  beginning `grn:<org>/`, names `<org>`'s own `Iam::Org` as its `org`,
  and has `members` and parents of `<org>`: an `Iam::Org` is of the
  organization its id names, anything else by the organization its GRN
  names. A change that breaks one refuses the whole request with
  `PERMISSION_DENIED`, as a type the caller does not own does.
- **A caller bound to an organization asks only for its own.** The
  action of an `Evaluate` or of an entry of `Evaluations` is of its
  service (`codehub:...`) and the resource is of its organization;
  anything else fails the call with `PERMISSION_DENIED`. The subject is
  not restricted: tenant isolation decides it (ADR-0137).
- **A check says what a write would say, and stores nothing.**
  `CheckPolicy` takes a permit's or a guardrail's text, or its choices,
  asks the writer the action that kind's write asks, and records
  neither a write nor a denial. It answers the write's refusals by line
  and column, or else the text laid out and, only where writing them
  gives the same policy, the choices (ADR-0427).
- **An entity type and an action are written qualified.** A type is
  `Iam::Org`, and an action `iam:org.read`, which is
  `Iam::Action::"org.read"`. The unqualified form is refused. An
  action id is `<type>.<verb>`, and a `<type>.*` group holds exactly
  that type's actions, so `iam:bot.*` does not reach
  `iam:bot-template.read` (ADR-0145). The platform's role table and
  its calls write the dot form, the names the manifests declare
  (ADR-0143 item 4, ADR-0145).
- **The platform alone writes a policy, over gRPC.** `CreatePolicy`,
  `AppendPolicyVersion`, `ActivatePolicy`, `RollBackPolicy`,
  `DeletePolicy`, `GetPolicy`, `ListPolicies`, `CheckPolicy`,
  `AnyPolicyDecides` and `PoliciesNaming` refuse a scoped caller whole.
  The last two are the
  platform's own questions and name no writer: a yes or a no, and which
  policies somebody wrote that name one entity. Each of the others names its writer, and the service evaluates
  the writer's action on the organization before it stores. A writer
  changes a role link only where it holds every role any version of it
  links, so a policy that ever linked an owner is an owner's to
  change. A writer lacking `iam:policy.read` is refused a write the
  same way whether or not the policy exists. Activation takes the
  version the service checked and is refused if the default has moved.
  With no writer, only a role link written or removed from a
  membership is accepted, and the identifiers opening `link-owner-`,
  `link-admin-` or `link-member-` are that write's alone: a writer
  changes nothing under one, and the platform makes effective or
  removes only a policy every version of which is that member's link
  (ADR-0161). The identifiers opening `link-scoped-` are the same for
  the scoped link of a team or a project on itself, named by
  `grant::scoped_link_policy` (ADR-0163).
- **A call a bot makes on policies is asked of everybody behind it.**
  The calls that name a writer or a reader take `actor`, the bot acting
  for them, and `askers`, the people and bots that bot was asked by, 20
  at the most (ADR-0473 decisions 2 and 17). The action, each role a
  link names, the right to write a `permit` and what a trial shows are
  asked of the writer, the bot and each asker, and one denied refuses
  the call.
  - The bot must be the writer's own, as a question's actor must, and is
    no asker. A bot among the askers is named with whom it acts for,
    but for an organization's own (ADR-0475 decision 6).
  - Where the organization itself is the writer, its bot and at least
    one person who asked are named. It is held to its own policies and holds no
    role to be asked of; the bot and the askers are.
  - The refusal carries the reason `BOT_DENIED` or `ASKER_DENIED`, and
    neither where the writer is denied. It never says which asker.
  - The record of a write, a purge or a denial holds the bot and the
    askers, and a trial's is the bot's.
  - **The order of releases.** A release from before these fields
    ignores them and asks the writer alone, and nothing in its answer
    says so. So the change that has the platform send them first asks
    the bot's side with `Evaluate` and its `actor`, or sends nothing
    until the service is known to have them.
- **A write is refused at once where the service is behind.** The
  platform numbers an organization's changes of who is in what, and says
  by `RecordCarried` up to which of them it told the service, which keeps
  the highest (`org_carried`, migration 000015) and answers it where it is
  over what it is told, for a platform whose database was set back. A
  write names the last one it rests on in `needs_carried`. Where that is
  over what is kept,
  the answer is `FAILED_PRECONDITION` with the reason `BEHIND`, under the
  organization's lock and before anything is asked, so no denial is
  recorded and nothing waits (ADR-0473 decision 7).
  - **The order of releases.** A release from before the field ignores it
    and decides on what it holds, as it always did, and it has no
    `RecordCarried`. A platform from before names no change. So the two
    beside each other give nothing more than each did, and close the gap
    once both are new.
- **An uninstall's purge is the platform's alone and evaluates
  nothing.** `PurgePolicies` deletes every policy of the organization
  any version of which names one of the request's entities: a role
  link as its principal or resource, a guardrail or a `permit` as an
  entity its text names anywhere, its scope or its conditions. It
  implements ADR-0192 decision 4, so an uninstall leaves no policy
  naming the installation or its instances, whoever wrote it, and a
  reinstall starts clean. A scoped caller is refused whole, as above.
  The request names its actor, each removal is recorded as the actor's,
  and an entity of another organization, or none, refuses the request.
  An `id_prefix` limits it to the policies whose identifier opens with
  it, as an install's purge of its earlier incarnation's `permit`s
  does, and one that is not a slug's characters refuses the request.
  The answer is the GRNs removed.
- **A `permit` never reaches an operator.** A decision for an
  `Iam::Operator` composes the organization's guardrails and none of
  its `permit`s, whatever a `permit` says (ADR-0146).
- **Removing a `permit` asks `iam:policy.delete`, not
  `iam:permit.write`.** Removal narrows, and an administrator can
  already forbid what a `permit` allows with a guardrail.
- **A question may leave the `permit`s out.** `without_permits` on
  `Evaluate`, `Evaluations` or an entry decides it as a `PermitRight`
  is decided, through `grant::judge_without_permits`; the AuthZEN
  binding does not carry it (ADR-0175).
- **A write is one transaction.** It takes the organization's lock,
  reads the policies and entities the writer is asked by, evaluates and
  stores (ADR-0473 decision 6). The feed takes the lock of each
  organization its changes are of, those its stored entities name among
  them, so a writer whose role or membership ended in this service
  before the write is stored is refused.
  - A lock is `pg_advisory_xact_lock` on one of 1024 slots, taken in the
    order of the slots and before any row. A transaction waits 5 seconds
    for a lock and is answered `UNAVAILABLE`. A holder that says
    nothing for 10 seconds is ended by the server, which frees it.
  - A process opens 16 connections. Batches hold at most 8 and writes,
    which take turns, 4, so 4 are left to the other calls.
  - While a release from before the lock runs beside this one, it takes
    none: a write of one and a change by the other can still cross.
- **An organization's `permit` is written by an owner and scoped to
  its organization.** Writing one is `iam:permit.write`, held by the
  `owner` role alone. A `PermitRight` is the allow of that evaluation
  for one organization and one writer, and a store given one made on
  another organization refuses it (ADR-0144 item 7, ADR-0145 item 4).
- **A type the caller does not own refuses the whole
  `ApplyEntityChanges`.** Any other fault refuses that entry, named by
  its index in the response, and the rest are written. A request holds
  at most 1000 changes, an id holds at most 512 bytes, a type 64 and a
  change 1000 parents.
- **An operator carries one attribute.** An `EntityUpsert` of an
  `Iam::Operator` may name `operations`, the actions its current
  delegation holds as wire-form names, `iam:bot.activate` (ADR-0146).
  An entity of another type carrying it, and an operation no manifest
  declares with `Iam::Operator` as a principal, refuse that entry, and
  each holds at most 1000. Field 6, the `bot` a standalone host's
  supervisor held, is reserved since the supervisor left the
  manifests (#3081). `Iam::Org` and `Iam::Operator` are the
  platform's, so a scoped caller writing either refuses its whole
  request, and no attribute can be written by a service that is not
  the platform. An
  operator is written in its organization's `Iam::OrgMembers` and
  `Iam::Org`, as a user is, and the platform's feed does not yet write
  that parent or either attribute.
- **A page may name who wrote it.** An `EntityUpsert` of an
  `Iam::Document` may name `author`, the `Iam::User` who wrote the page
  or answers for the bot that did (ADR-0507 decision 23). An entity of
  another type carrying it, and an author that is no `Iam::User`, refuse
  that entry. The platform does not send it yet.
- **Tenant isolation has no exception.** The isolation `forbid` holds
  for every action, principal and resource type, and nothing lifts it
  (#2975 removed the consent exception ADR-0147 carried). A
  `message.send` from a bot to a bot still needs the bot's worker role
  link (ADR-0351), and the engine also reads the sender
  organization's guardrails (its `forbid`s alone) on a send across
  organizations, named `<org>/<id>` so that two organizations' ids
  never collide.
- **A hosted operator holds what its `operations` list names.** One
  system policy per delegable operation permits an `Iam::Operator`
  of the resource's organization whose `operations` holds it, and a
  guardrail forbids it as it forbids any principal. `Iam::Operator` is
  a principal of those ten actions and of no other.
- **The platform's writes are checked by type alone.** The types of
  its `org`, `members` and `parents` are not judged against it, since
  it writes every organization.
- **The caller's address is `GARAM_POLICY_ADDR`,** unset until the
  platform's delivery exists. `POLICY_ADDR` is where this service
  listens.

## Transport

- **The contract and its HTTP binding share one listener,
  `POLICY_ADDR`.** The TLS handshake offers `h2` and `http/1.1`, so a
  gRPC client and a client with no HTTP/2 reach the same port under the
  same certificate, and no setting is added for either.
- **The contract is served over TLS and in no other way.** Every setting
  `policy serve` reads is required, so with either half of the pair
  unset it refuses to start, and no setting turns TLS off: a bearer
  token rides this connection (ADR-0138), and ADR-0125 rules out network
  position. The local stack is no exception, since `policy-tls` writes
  it a throwaway pair.
- **The pair takes the machine listener's terms.** The key file is
  readable by its owner alone, and its owner is the process's user
  (`deployment-contract.md`). It is read at start, so a rotation is a
  rollout, as ADR-0138 states of the verifying keys; the machine
  listener's re-read on each handshake is not built here.
- **`/healthz` and `/readyz` answer on `POLICY_HEALTH_ADDR`, in
  plaintext.** It is a port of its own, as `GARAM_MACHINE_HEALTH_ADDR`
  is, and carries no credential. `/healthz` reads nothing outside the
  process, and `/readyz` answers while the database does. `/metrics`
  answers on it too, in the Prometheus text format, holding counts and
  no name: `garam_policy_denials_lost_total`,
  `garam_policy_denials_omitted_total`,
  `garam_policy_denials_overflowed_total`,
  `garam_policy_denial_queue_full_total` and the gauge
  `garam_policy_denial_queue_depth`. A lost denial is one whose record
  failed, passed its 2 s bound, met a full queue, or was still queued
  at shutdown; `queue_full` is a part of it. An omitted denial has no
  organization the service holds, or a field past its bound. An
  overflowed one met an organization at its cap and is counted in its
  `denial-overflow` record.
- **A denial is recorded off the answering path.** The answer is
  decided and sent, and the denial waits in a queue of 4,096 for one
  worker that records them in order, each under the 2 s bound. A write's
  record stays in its own transaction. A full queue answers the denial
  and counts it as lost (and in `queue_full`): the answer never waits
  on the store. At shutdown the service gives the queue 5 s to empty,
  then abandons what is left and counts it as lost. `ListAuditRecords`
  waits up to 2 s for the denials queued before it, so a read sees the
  denials answered before it; on a timeout it lists what is stored.
  Neither bound is a setting.
- **Postgres TLS is `rustls` on `ring`,** the provider the gRPC listener
  already uses, so the binary links one TLS stack and needs no OpenSSL
  on a scratch image. `POLICY_DATABASE_URL`'s `sslmode` decides whether
  a connection is encrypted and what it verifies. `sslrootcert` names
  the database's root, and without one it verifies against the system's
  roots, which the image ships.

## AuthZEN binding

The service serves OpenID AuthZEN Authorization API 1.0 beside its gRPC
contract, as HTTP/1.1 and JSON on the same listener (sections 5, 6, 7,
9 and 10 of the specification). The bearer token is verified, and the
caller bound, as `Callers` states for gRPC, and both transports reach
one implementation of the decision and of the entity write.

| Route | Does |
|-------|------|
| `POST /access/v1/evaluation` | `Evaluate` |
| `POST /access/v1/evaluations` | `Evaluations` |
| `GET /.well-known/authzen-configuration` | names the two endpoints above; asks for no token |
| `POST /garam/policy/v1/entity-changes` | `ApplyEntityChanges` |

- **Bodies are the specification's.** A request carries `subject`,
  `action`, `resource` and `context`, and the answer is
  `{"decision": bool}` with the gRPC reasons under
  `context.reasons`, each a `policy_id` or an `error`, which
  `docs/architecture/authz.md` states the names of. Fields the
  binding does not know are ignored. A `subject` or an `action`
  carrying `properties` is a malformed body, since a decision reads
  those grounds for itself.
- **The type `grn` stands for the id's own type** (ADR-0149 item 2),
  for a subject, a resource and the entities of an entity feed. The
  entity type is the one whose `@grn` is the id's last type segment,
  in the manifest of the id's service, so
  `grn:acme/codehub/repo/4821` is `Codehub::Repo`. A Cedar type name
  is accepted as before, `Iam::OrgMembers` having no `@grn` and so
  being named by its Cedar type alone. An id no manifest declares, a
  string that is no GRN, or one with a type segment without its id
  is a 400, and refuses the whole request, as a malformed body does.
  A `#locator` is dropped to find the type and the id is passed on
  unchanged. gRPC has no such type: its `type` is always a Cedar type
  name.
- **A context is what the action's schema declares.** `context` of an
  evaluation, over gRPC as over HTTP, reaches the decision, and the
  schema refuses a key or a type the action does not declare: a
  single evaluation fails `INVALID_ARGUMENT` (400), and an entry of a
  batch is denied with the fault as its reason. `codehub:repo.read`
  and `repo.write` declare `path`, a string, and a question about the
  whole repository omits it, so a rule on it names `context has path`
  first. A resource carrying `properties` is still refused.
- **`context.actor` names the bot acting for the subject** (ADR-0362
  decision 6, ADR-0367), in the form garam's `sandbox-capabilities`
  1.0.0-rc.5 gives it: `{"type": "bot", "id": "<act.sub>",
  "properties": {"iss": "<act.iss>"}}`, `properties` left out where
  the `act` names no `iss`. The binding takes it out of the context
  before the schema reads the rest and passes it as the contract's
  `actor`, so Cedar's context never holds it; an actor holding any
  other key is a 400. The service refuses an actor whose `type` is not
  `bot`, whose `id` is not a bot's GRN, or whose `iss` is not the
  issuer it verifies tokens against; an empty `iss` is not checked.
  It does not check that the bot is the subject's, which the exchange
  that issued the token did. An action's property named `actor` is a
  400. A question with an actor is
  decided with the subject and with the bot as principal, and allowed
  where both are; for an outside service the bot is the caller its
  registration names by the bot's GRN. An organization as the subject
  asks only with an actor, and its side is that the resource lies in
  it; alone it is refused as a principal the action does not apply
  to. An entry's actor replaces the request's.
- **Evaluations are decided several at a time and answered in the
  order asked.** The entities of every question are read first, and
  then each organization's policies once for the batch; the next
  request reads them again (ADR-0402). Top-level
  `subject`, `action`, `resource` and `context` are the defaults of an
  entry that omits them, and entries that share a resource type and id
  are never merged. Only the `execute_all` semantic is served, named
  or by default, and any other `evaluations_semantic` is a 400.
- **The entity-changes body is the JSON form of
  `ApplyEntityChangesRequest`,** and its answer that of the response,
  under the same bounds, the same per-entry faults and the same caller
  checks. A change holds an `upsert` or a `delete`, not both, and a
  `sequence` is a string or a number.
- **The metadata names the endpoints under the host the client
  reached.** A request that names no host is a 400.
- **`X-Request-ID` is echoed where it is sent,** on a refusal as on an
  answer.
- **A refusal is the gRPC status's message, in plain text, under the
  status this table gives it.** A denial is no refusal: it is a 200
  with `decision: false`.

| gRPC status | HTTP status | When |
|-------------|-------------|------|
| `UNAUTHENTICATED` | 401 | no token, or a token that does not verify |
| `PERMISSION_DENIED` | 403 | a `sub` the service does not serve, a scoped caller asking or writing outside what it is bound to, a type it does not own |
| `INVALID_ARGUMENT` | 400 | a malformed body, a missing field, a GRN no manifest declares, a context the schema refuses, a refused actor, a request over its bound, an unserved semantic |
| `UNAVAILABLE` | 503 | a store that cannot be read or written |
| any other | 500 | the service could not decide |

The token is checked before the body is read, so a request with neither
is a 401.

## Analysis

`crates/decision/tests/analysis.rs` proves properties of the system
tier with `cedar-policy-symcc` and cvc5, for every request and entity
store the schema admits (ADR-0130 §5). `policy/Makefile` pins the
solver and fetches it under `target/`. They hold that:

- no system policy and no link can error on a request the schema
  admits;
- with every link and a `permit` on everything, a request reaches a
  resource only for a member of its organization, and nothing else
  does;
- the tier alone allows a bot's sending, an installation's sending
  where its app holds it and an operator's ten delegable operations,
  and denies every other request.

`make -C policy ci` is the fast gate, and `make -C policy stack-up
suites` runs the store tests against Postgres and the analysis.
`docs/convention/stack-rust.md` governs the workspace.
