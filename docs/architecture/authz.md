# Authorization

Org-scoped permission decisions, served by the policy service
(`policy/`, a Rust service deciding Cedar policies, see
[ADR-0130](./adr/0130-the-policy-engine-is-a-rust-service-deciding-cedar-policies-behind-an-authzen-shaped-grpc-contract.md)).
The platform's earlier engine, `garam serve authz`, is removed
([ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)).

## Contents
- Decided and not yet built
- Policy document
- Evaluation
- Statement collection
- Policy persistence
- Managing policies over HTTP
- Policy attachment
- A decision for a bot
- A bot on the browser-facing listener
- Components
- Roles vs policies
- Explain
- Constraints

## Decided and not yet built

[ADR-0130](./adr/0130-the-policy-engine-is-a-rust-service-deciding-cedar-policies-behind-an-authzen-shaped-grpc-contract.md)
replaced the platform's earlier engine with `policy/`, a Rust service
of its own (#1689), and the engine is removed (ADR-0177). The sections
from Policy document to Policy attachment say what the engine did and
where each part went.

`policy/` holds the contract, the schema, the system tier, its stores of
grants and entities, the access report and the binary.
[ADR-0138](./adr/0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md)
states how a caller authenticates and how an owner writes, and
`ApplyEntityChanges` serves that write. The platform signs its own calls
with a minimal signer, and
[ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
decides the issuer: garam is an OIDC issuer whose exchanged token a
service verifies offline, and each service calls the policy service
directly under its own caller token, owning a Cedar namespace and
feeding its own entities. Nothing of that issuer is built.
[ADR-0140](./adr/0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md)
closes who may call: `platform` and each platform app's installation,
every other `sub` refused, and each caller writing only the types it
owns. The list is `policy/README.md` §Callers. ADR-0141 supersedes in
part its §2: the platform asks for no app's checks, since an app asks
the policy service itself, and the list stays closed and static.

The platform has a client that asks the policy service for a decision
(`platform/internal/policydecision`, #1915): `Evaluate` and
`Evaluations` as the caller `platform`, `probe` where its caller says
so, the reasons returned as a set, and a service that cannot be
reached answered with an error a caller reads as a denial. It reads
one refusal of the service as a denial itself
([ADR-0167](./adr/0167-the-policy-service-names-a-refusal-for-a-principal-the-action-does-not-apply-to-and-the-client-reads-it-as-a-denial.md)):
a question whose principal type the action does not apply to, which
the service refuses as `INVALID_ARGUMENT` with the reason
`PRINCIPAL_NOT_APPLICABLE` in a `google.rpc.ErrorInfo` detail, so a
hosted operator asked an `iam` action it holds no route to is denied.
A question whose bot is not its subject's, which the service refuses
with the reason `ACTOR_NOT_SUBJECTS`, is a refusal of its own, which the
platform reads against its own records: one garam still holds, of
which the service has not heard yet, is answered 503, as a service that
could not be reached is, and any other 403. A cluster's bot whose
declaration was deleted is refused before, 401, its token no longer
accepted. In a batch it denies its entry alone and says that the bot was
refused, so a caller asking for one bot answers as above. Every other
refusal, an unknown action, a resource of the wrong kind and a context
the schema does not name among them, stays an error. It decides what both listeners
ask it: `serve machine` every message send
([ADR-0168](./adr/0168-the-machine-listeners-send-is-the-policy-services-decision-consent-included.md)),
and each listener a user's delegated operation authority and a hosted
operator's controller proof, read current. `serve api` does not start
without it. Its policy endpoints are removed
([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)).

The browser listener asks it too
([ADR-0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)):
a handler's own enforcement (`allows`) and each candidate of the holders
list are one `Evaluate` of the signed-in user or candidate, the action
and the resource, and the `checkPermissions` pairs `Check` alone decides
are one `Evaluations` request
([ADR-0463](./adr/0463-a-parsed-policy-is-kept-past-its-request-and-a-permission-check-asks-in-one-batch.md)),
over the state the
platform has delivered and not read current, since a writer waits for
its marks to be delivered (ADR-0146 item 5). Which is a probe is stated:
each `checkPermissions` pair, each holder candidate, the bot read that
admits bots among them and each kind a search offers are asked as
probes, and the handler's enforcement and the holders list's
`iam:org.member-list` check are attempts. Any error of the service is a
503 `unavailable`, never an allow; a forbid is a 403. Membership of the
organization is checked by the platform before the service is asked. A
list and the search ask it too
([ADR-0172](./adr/0172-the-lists-and-search-filter-through-the-policy-services-evaluations-as-probes-and-checkpermissions-answers-permit-write.md)):
`list_visibility.go` puts one probe on each object of a page, on the
object's own read and through `askedOn`, in one `Evaluations` call (as
many as it takes past the service's 1000), and keeps those allowed; an
error of the service is a 503 `unavailable`. `checkPermissions` answers
`iam:permit.write` on the organization the same way, and the four policy
writes (`attach`, `detach`, `update`, `delete`) on the organization or
on a policy. The service's `Evaluate` and `Evaluations` take
`without_permits`, which leaves the organization's `permit`s out of the
decision as the write of a `permit` does, through the one function
`PermitRight::ask` also uses
([ADR-0175](./adr/0175-the-policy-services-evaluate-and-evaluations-take-a-without-permits-option-deciding-as-a-permit-write-does.md)).
`checkPermissions` asks it for `iam:permit.write` and for no other
action (`actionRules`' `withoutPermits`), so a `permit` naming the
action does not make the check allow what the write refuses.
`iam:bot.configure` on the organization is answered as `Check` decides
it, and applying a skill refuses a bot whatever it holds
(`skillManager`), so a bot answered allow is still refused the apply.
The
explanation (`permission_explanation.go`) asks the service's `Evaluate`
as a probe and names the policies its reasons give
([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)),
so nothing on this listener asks an evaluator of its own.
`searchPolicies` (`search.go`) and the count the organization deletion
makes (`org.go`) read the organization's policies through the relay's
`List` (#1990): the search matches the needle on each name or
identifier, case aside, in the platform, since the service has no search
of its own, and then filters by `iam:policy.read` as above. The engine,
its store and its tables are removed (ADR-0177), and so is the
`PolicyManager` seam. The parity matrix that reported where the two
engines differed is retired.

**A batch of questions is one read of the policies**
([ADR-0402](./adr/0402-a-batch-of-questions-reads-an-organizations-policies-once-and-is-decided-several-at-a-time.md)):
`Evaluations` reads the entities of every question first, then an
organization's policies once, composed once for the whole batch, and
takes several questions at a time, answering in the order asked. No
question is decided by policies older than its entities: the platform
delivers a page's restriction before the page, so whoever finds the
page finds it restricted.
No policy read is kept past the request, so a write the service has
answered is read by the next one. What a guardrail's or a `permit`'s
body parsed to is kept, and answers only a row holding that body whole
([ADR-0463](./adr/0463-a-parsed-policy-is-kept-past-its-request-and-a-permission-check-asks-in-one-batch.md)). The entities of a batch are read in one
statement, by index lookups alone, over a connection with `jit` off,
each question is decided on those it would have read by itself, and a
batch with a question its caller may not ask reads none
([ADR-0414](./adr/0414-a-batch-of-questions-reads-its-entities-in-one-statement-and-the-policy-service-compiles-no-statement.md)).
What was read is parsed once for each subject and resource, so the
actions a batch asks of one pair share the parse.

**An outside service asks the policy service** under
[ADR-0348](./adr/0348-the-policy-service-decides-for-registered-outside-services-by-the-names-mvmd-gives-and-an-outside-service-asks-only-of-its-own-organizations-resources.md):
a service garam does not run, such as the node agent of a sandbox
executor (mvmd's), is registered
by the `sub` of its issuer-signed client-credentials token, with the
one manifest service it asks about, `sandbox`, its organization and
the namespaces of that organization's resources. It words the question
as the workspace node API does (`caller`, `sandbox`, `sandbox.wake`),
carries nothing of garam's, asks only its own organization's resources,
and writes no entity. `policy/schema/sandbox.cedarschema` is the
manifest, its types `Sandbox::Caller` and `Sandbox::Sandbox` and its
actions `sandbox:sandbox.<verb>`
([ADR-0352](./adr/0352-the-policy-services-manifest-for-a-sandbox-executor-is-sandbox-and-names-sandbox-caller-and-sandbox-sandbox.md)), and the
organization's role links and `permit`s decide for the caller's GRN.

**Two further decisions are taken, both partly built.** The policy
service loads `policy/schema/iam.cedarschema`,
`policy/schema/codehub.cedarschema` and `policy/schema/sandbox.cedarschema` as one schema, and the platform's
role table and console write `iam:<type>.<verb>`. An organization
writes role links, `forbid` guardrails and `permit` policies, the last
only in the policy service: nothing sends one yet.

- **A service is declared by one manifest**
  ([ADR-0143](./adr/0143-a-service-is-declared-by-one-manifest-that-is-its-cedar-schema-and-garam-serves-what-the-manifests-say.md)).
  It is the service's Cedar schema file,
  `policy/schema/<service>.cedarschema`, declaring one namespace, `Iam`
  or `Codehub`, with annotations for the service's name, an entity
  type's GRN type and the caller that writes it. The GRN catalogue
  ([grn-model.md](./grn-model.md) §Types by owning service) is generated
  from the manifests; the issuer's audience list and the closed list of
  callers are checked against them; and which caller writes which type
  is read from the annotations. An action is `<service>:<type>.<verb>`
  ([ADR-0145](./adr/0145-an-action-is-a-type-and-a-verb-joined-by-a-dot.md),
  which replaced ADR-0143's hyphen, so a name parses one way) and every
  action moves: the platform's `<type>:<verb>` became
  `iam:<type>.<verb>`, so `iam:org.delete` is
  `Iam::Action::"org.delete"`, in the roles, the console
  and the system tier, and a type's group `iam:<type>.*` holds that
  type's actions and no other's. A role is the `Iam` namespace's, and a
  service's action joins one by naming its group in its own manifest.
  The platform serves a read-only registry of services, types and
  actions, answered from the catalogue generated from the manifests.
  Adding a service is one pull
  request adding one manifest, with the proofs the ADR lists.
- **An organization may write `permit` policies**
  ([ADR-0144](./adr/0144-an-organization-may-write-permit-policies-over-resources-inside-itself.md)).
  Its resource scope is inside the organization and the write refuses
  one that is not; tenant isolation stays above it; it names only what
  the manifests declare, and `Explain` names it as any policy. It still
  cannot touch the system tier or permit across organizations. Writing
  one is the action `iam:permit.write`, held by `role-owner` alone and
  outside `iam:policy.*`, which whatever serves the write asks for
  first; another role writing one, bounded by what it holds, is open.
  The console's editor and the platform's switch are #1689 slice 4.
  Built (#1780): `grant::Body::permit` takes a `PermitRight`, which
  only an allowed evaluation of `iam:permit.write` for the writer on
  the organization's `Org` makes, so a `permit` is stored only through
  a path that asked; the right's organization and writer are written
  into the stored body and the store refuses a mismatch. The right
  comes from the owner role alone: it is asked with the organization's
  `permit`s left out, so no `permit` confers it and a guardrail can
  still take it away. Making a stored `permit` version effective,
  `activate` or `roll_back` to it, takes a `PermitRight` too. The write
  admits `resource == E`, `resource in E` and `resource is T in E`,
  where `E` is an entity of the organization or its `Org`, and refuses
  `resource` alone, `resource is T` alone and an `E` of another
  organization. The principal scope is not read. A `when` or `unless`
  is bounded as a guardrail's is. A decision composes the
  organization's `permit` policies beside its guardrails, and
  `access-report` lists one by its id, and a `permit` never reaches an
  operator: a decision for an `Iam::Operator` composes the
  organization's guardrails and none of its `permit`s. An RPC writes
  one (item 3 of ADR-0146). Not built: a check of an entity literal in
  a `permit`'s principal scope or condition.

**Built of ADR-0143** (items 1, 2, 3, 4 and 5): the two manifests, the
`manifest` crate that reads them, `lib/grn`'s generated catalogue, the
`make -C policy check-gen` that holds the catalogue, the audience list
and the caller list to the manifests, the types a caller may write read
from `@caller`, qualified types and `<service>:<type>.<verb>` actions
on the wire with the unqualified form refused, the `Iam` roles, and
`iam:permit.write` declared in `role-owner` alone. The platform's
outbox sends `Iam::` types under migration 000070. Item 4 renamed the
platform's own actions, in `role.go`, the console, the
CLI and the SDKs, and migrations 000071 and 000072 rewrote the
operations stored in delegation grants and authorities, the second to
the dot form of ADR-0145; no stored policy document was converted, and
`platform/internal/org/action_manifest_test.go` holds the platform's
names to `grn.Actions()`. Item 6, the registry, is built (#1788):
`getRegistry` and `describeGrn` ask for a signed-in caller and no
permission, since they answer what the manifests declare and read no
entity. **Not built:** item 7's proofs for a new service.

**codehub as a service is built in the policy service (#1815).**
[ADR-0149](./adr/0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md)
decides a `Codehub` manifest with the entity type `Codehub::Repo`
(`grn:<org>/codehub/repo/<id>`, codehub's immutable id) and the actions
`codehub:repo.read`, held by members too, `repo.write`, `repo.create`
and `runner.administer`, held by owners and administrators, and
`org.use` on an organization in place of `create_organisation`. A path
is asked as the exact UTF-8 context key `path` and is no entity.
The manifest, `Caller::Codehub` (scoped to its organization), the
declared `path` context on both transports and the HTTP binding's
type `grn` are built. A resource's properties are still refused.
[ADR-0206](./adr/0206-codehub-asks-to-run-release-and-delete-a-repository-and-to-delete-its-organization.md)
adds `repo.run`, `repo.release` and `repo.delete`, which covers a
restore, each asked of a whole repository with no `path` and held by
owners and administrators, and `org.delete`, held by owners alone.
[ADR-0376](./adr/0376-codehub-asks-to-propose-to-a-repository-and-it-is-held-as-release-is.md)
adds `repo.propose`, asked and held as `repo.release` is.
[ADR-0407](./adr/0407-codehub-asks-to-pull-and-push-images-and-to-keep-secrets-and-no-bot-asks-for-secrets.md)
adds `repo.image_pull`, held as `repo.read` is, and `repo.image_push`
and `repo.secrets`, held as `repo.write` is, each asked with no `path`.
No bot's token carries `repo.secrets`: the platform refuses a scope
naming an action of its one list of those no bot may ask. A verb may
hold `_`. The platform's role table holds the thirteen actions.
**Not built:**
codehub's outbox with a sequence per entity, which feeds its
repositories, and the runner as an `Iam::Bot` that codehub registers
and that holds no role by default.

**The platform's outbox, its delivery and its signer are built.** Under
ADR-0140 triggers mark each entity a row change reaches, in a set
holding one row per entity and no document, and a loop reads each
entity's state at delivery under one shared sequence. It is off by
default, so a deployment with no policy service writes no rows and runs
no loop, and a later one starts by a backfill from the owners' tables,
which `garam policy-feed start` runs and `stop` undoes. The chart runs
`garam policy-feed ensure`, which starts it only when it is off, after
every install and upgrade, and `garam policy-feed status` reads it
([ADR-0240](./adr/0240-the-chart-turns-the-policy-feed-on-after-every-install-and-upgrade-and-garam-policy-feed-status-reads-it.md)). Restoring the
platform's database rewinds that sequence, so it means rebuilding the
entity store.

**The switch is decided, and built only in the policy service's write.**
[ADR-0146](./adr/0146-the-platform-decides-through-the-policy-service-which-stores-an-organizations-policies-and-holds-its-role-links.md) has the
platform's browser and machine listeners decide through the policy
service alone; of what follows, only what a bullet says is built is
true of the platform.

- **One evaluator.** `garam serve authz`, its gRPC, its policy tables,
  its change notification and `CheckCurrent` are removed (ADR-0177),
  and no stored document of the earlier format is converted. The
  policy service is required in every deployment, and a listener that
  cannot have a request decided refuses it.
- **The service serves the write.** Built: seven gRPC RPCs write and
  read role links, guardrails and `permit`s, with versions,
  activation, roll-back and removal, and the HTTP binding gains no
  write route. Only the platform calls them; a scoped caller is
  refused whole. The request names the writer and the service
  evaluates the writer's action on the organization in the transaction
  that stores, which holds the organization's lock as the feed's writes
  do ([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
  decision 6): `iam:permit.write` for a `permit`, the policy
  actions the Iam manifest declares for the rest. A writer links only
  a role it holds, so an admin cannot link `role-owner`. A write with
  no writer is accepted for a role link alone, written or removed from
  a membership. A policy keeps the kind of its first version.
  Built in the service, and sent by no caller yet: each of these calls
  names the bot acting for its writer and who asked that bot, and what
  it asks is asked of all of them (decisions 2 and 17). A refusal says
  whether the writer, the bot or an asker is denied, and not which
  asker.
  A write also names the number of the last change of the organization
  that it rests on (`needs_carried`), and is refused with the reason
  `BEHIND` where the service was not told so far
  ([organizations.md](./organizations.md), decision 7).
- **A member's role is a role link.** The platform writes it from the
  membership, as the caller `platform` and with no writer, and the
  outbox carries it, so a rebuild rewrites it. Built for an
  organization membership (#1878), by the rules of §Role links under
  Delivery. A member whose membership is suspended
  (ADR-0366) has no role link, no place under the organization's members,
  teams or projects, and no link on a bot they registered, until they
  are resumed. A group's and a project's roles are written the same way
  as scoped links (#1896, ADR-0162), and a user holds no role of its
  own: `users.roles` is removed.
- **A writer reads its own write.** A request that changes an entity, a
  membership or a policy waits, up to a bound of 5 seconds, until
  the outbox marks it wrote are applied, and is answered as
  unavailable if they are not. Built for the four requests that write
  an organization membership: creating an organization, accepting an
  invitation, registering by one, and deleting an organization, and
  for the two requests that write and end an operator's delegation
  (§Operator operations under Delivery), and for creating, updating
  and deleting a group or a project, which wait on its scoped link's
  mark (§Role links). A request that changes any other entity does not
  wait, and the policy write the platform
  relays (§Managing policies over HTTP) waits for nothing: the service
  stores it in the call that decides it.
- **Every present capability has a place.** The ADR's inventory gives
  each origin of a statement and each surface that reads a decision
  its form. A hosted operator's delegation, handed to the earlier
  engine as a per-call Allow, becomes an attribute of the operator's
  entity that a system policy per delegable operation reads. The
  policy service holds this half (#1805): `Iam::Operator` carries
  `operations`, joins the principals of the ten delegable actions
  alone and sits in its organization's `Iam::OrgMembers`, and a system
  policy per operation permits an operator of the resource's
  organization that holds it. The platform feeds the attribute and the
  operator's place among its organization's members (#1891, §Operator
  operations under Delivery), and still decides an operator's authority
  itself until its own round: the policy service holds the operations
  and no request asks it about them yet. A standalone host's
  supervisor was the second such identity
  ([ADR-0164](./adr/0164-the-policy-service-decides-a-supervisors-activation-of-the-agent-it-holds.md)),
  until garam kept no supervisor ([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)):
  the platform feeds none and deleted the ones it had fed
  (§Supervisors under Delivery), and garam#3081 took its entity type,
  its system policy, its `bot` attribute and the action that approved
  a standalone host out of the manifests and garam's catalogue. Only an
  owner writes a `permit`, so an administrator keeps assigning the
  roles it holds and writing guardrails and no longer writes an
  `Allow`.
- **A registered bot is the principal of its own product work.** It
  calls the platform's products and orders routes with the bearer of its
  own credential, and its worker role link holds `iam:product.read` and
  `iam:product.work` and not `iam:product.manage`; an organization
  narrows it with a forbid
  ([ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md),
  [ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)).
- **A registered bot works in its organization's Cowork as itself.** It
  calls the Cowork routes with the bearer of its own credential, and its
  worker role link holds `document.read` and `document.write` and not
  `document.manage`; only the bot writes its own memory drawer, only
  its owner reads it beside it, by `bot_memory_owners` and by no policy
  (ADR-0393 decision 10), and an organization narrows the rest with a
  forbid
  ([ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md),
  [ADR-0295](./adr/0295-a-bot-finds-acts-wakes-and-remembers-in-cowork-through-typed-tools.md)).
  A personal bot is asked about there together with its owner, the
  owner as subject and the bot as actor, so a page its owner may not
  open the bot does not open either, a page shared with the bot alone
  among them
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)).
- **A Cowork page is an `Iam::Document`, and every page route asks the
  policy service on the page.** `document.read`, `document.comment`,
  `document.write` and `document.manage` apply to a page as to the
  organization, and `document.errand`, which owners, administrators and
  members hold, is asked of a person who has a bot of their own do a task
  on it. The platform feeds each page, and writes as policies
  with no writer, under the reserved prefix `doc-`: a share, which is a
  permit naming a person, a bot or an `Iam::Team`, "only those listed",
  which is a forbid `unless` the principal is in the page's
  `Iam::Listing` of a role that carries the action, a bot's home, which is a forbid `unless` the principal
  is the bot or its owner, and the organization's default role, which
  is a permit for its members. A member's role holds `document.read`
  alone. Commenting, changing one's own comment and resolving ask
  `document.comment`, the last two `document.read` as well since they
  answer the comment, and so does commenting on some words, since the
  answer tells whether the page holds them. Deleting another's asks
  `document.manage`; a bot whose comment newly mentions someone also needs `message.send`
  ([ADR-0383](./adr/0383-a-conversation-is-held-to-the-first-and-last-character-of-its-words-its-place-is-sealed-in-its-first-comments-row-and-a-comment-asks-who-reads-before-it-is-written.md)).
  The role a principal holds on a page does not exceed the role
  given them by the list of the page, or of any page above it, that is
  listed only, whether a share of a page above or below, the default role
  or a role on the organization gives more. A share can be of the page
  alone (`pageOnly`): its permit names the page by `==`, its principals
  are in listings of their own that pass on that page and not under it,
  and it gives no `manage` and counts for none. It answers for what the
  page says and its values: moving, deleting or restoring the page and
  putting one under it ask with `reach` in the context, which it does
  not answer (`cowork.page_only`). A move that would give anybody a
  higher role on the page, by a share of the page it goes under or of
  one above that, needs `document.manage` on the page
  (`cowork.move_gains`). Giving a task makes one
  for an assignee, and for the owner of an assigned bot, where the
  service denies them the page, and asks `document.manage` of the giver
  first
  ([ADR-0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md)).
  A bot an organization runs is shared a page as a registered one is,
  never to manage it, and its shares go with it. A page that is listed only
  keeps a member who holds `document.manage` under that rule through a
  change of its own list, a move and a team's deletion, which are refused
  otherwise (`cowork.no_manager`). It has none while a list above it holds
  its managers lower, its managing team is empty or its only manager is
  suspended: taking access away is not refused for it, and nobody is
  given it. A restriction the service refuses for good leaves the page
  and what is under it out of the service, which denies them to everyone.
  Not built: the owner
  sharing a bot's home with the organization does not narrow the home's
  forbid to its memory page, because no field of the share API says it;
  the permission check asks `document.comment` on the organization only,
  because `PermissionResourceType` has no `document`
  ([ADR-0373](./adr/0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md),
  [ADR-0356](./adr/0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
  decision 9).
- Built in the policy service (#1785), not yet relayed by the
  platform: every denial and every write of a policy is recorded by
  the policy service for the organization of the resource, and an
  organization's owners and administrators read it on
  `iam:audit.read`
  ([ADR-0148](./adr/0148-the-policy-service-records-every-policy-write-and-every-denial-for-the-organization-it-concerns.md)).
  A write is recorded in its own transaction, so one that cannot be
  recorded is not made. A denial is recorded after the service decides
  it, and is queued for a worker that records it off the answering
  path. One whose record cannot be written, or that meets a full queue
  or a stop with it still queued, is answered anyway, the failure
  logged and counted as lost, and read on `/metrics` of the service's
  health listener. Not built: the platform's relay of
  `ListAuditRecords`.
- **A caller states its probes.** A question a caller asks to filter a
  list or to decide whether a connection may write carries `probe` on
  its own entry of the batch, so a denied one is not recorded; every
  question a person or a bot made states nothing and is an attempt
  (ADR-0148 item 2). The platform's own questions are not asked of the
  policy service yet (#1784), and the round that asks them states the
  same of its filters and controls before the record is deployed
  with them.

[ADR-0147](./adr/0147-a-message-between-two-consenting-organizations-is-tenant-isolations-one-exception.md)
made a message between two bots of two consenting organizations
tenant isolation's one exception, and
[ADR-0321](./adr/0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md)
supersedes it: the consent relation is gone, the platform feeds no
`consents`, and the machine listener admits a send across the
boundary to a bot whose contact is public without asking the
service, so tenant isolation holds as written. #2975 removed the
schema's `consents` attribute, the `iam:consent.*` actions and the
isolation policy's `unless` branch, and migration 000006 strips the
attribute from stored organizations.

[ADR-0248](./adr/0248-the-policy-service-decides-what-a-bot-does-on-its-pc-with-the-bot-as-principal-and-the-thing-it-does-it-on-as-context.md)
adds what a bot does on its PC: `bot.tool-call`, `bot.site-reach` and
`bot.secret-use`, each a `Bot` asking about itself with the tool, the
host or the secret as the request's context, so a policy names
`context.site` and the like. The worker role holds them, and an
organization narrows with a forbid. `policydecision.Question` carries
the context to the service.

[ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
asks for a bot acting by its delegated token the owner as subject and
the bot as actor, which the service allows only where it allows both;
so `message.send`, `bot.tool-call`, `bot.site-reach` and
`bot.secret-use` apply to a `User` as well as a bot, and
`role-owner`, `role-admin` and `role-member` hold them beside
`role-worker`. A person with no actor is allowed one of them,
`message.send` asked on the organization, which is writing to one of its
people
([ADR-0501](./adr/0501-a-person-writes-to-another-by-themself-where-message-send-is-asked-on-the-organization.md)).

[ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
removes every permission that read a bot's ownership or a bot's type.
`role-worker` holds what a bot does: the documents, the products,
`message.send` and the three PC actions. The platform links it at
organization scope to each live bot: an organization bot, a live
declaration or an active registration. A person may hold it too.
`role-bot-owner` holds `bot.watch`, `bot.pc-host` (revising the SOUL,
setting isolation, telling which AI runs the bot, issuing the
credential) and `bot.register` on one bot. It is linked in the bot scope, `RoleScope::Bot`, from a
registration's owner to the bot, and kept until they leave the
organization or the registration is deleted. No organization role holds `bot.watch` or `bot.pc-host`. The
four `bot-*` system permits are gone, and the platform's registration
routes ask the policy service instead of comparing owners. A bot's
memory alone goes by the owner `bot_memory_owners` names, which stays
when the registration ends (ADR-0393 decision 10).

[ADR-0319](./adr/0319-a-cowork-page-is-asked-of-a-bot-as-a-markdown-file-of-the-owners-chat-and-an-organizations-server-decides-first-whether-the-bot-may-read-its-page.md)
asks `document.read` of a bot before the desktop hands it one of the
organization's Cowork pages: `checkCoworkBotRead` puts the bot declared
or registered there to the service as the subject with the
organization as the resource, as a probe, and answers allow or deny
without the reasons. A member's personal bot is not a principal of the
organization, so it is answered by the member's own `document.read`,
which the route requires of its caller.

**What a decision's reasons name.** The platform explains a permission
by recomputing the identifiers of the caller's membership links
([ADR-0161](./adr/0161-the-platform-alone-writes-under-the-identifiers-of-a-members-role-links-and-only-that-members-link.md)
`grant::link_policy`), and of its teams' and projects' scoped links
([ADR-0163](./adr/0163-the-platform-alone-writes-under-the-identifier-of-the-scoped-link-it-derives-from-a-groups-or-a-projects-roles.md)
`grant::scoped_link_policy`), and matching them against the
`policy_id` of each `Reason` an `Evaluate`, or an entry of
`Evaluations`, returns; no explanation call is asked of the service
(#1796). The reasons are those of the policies that decided, and a
test through the server (`reason_cases`) holds each row:

| decision | the reasons name |
| --- | --- |
| allow by a member's link | that link's reserved identifier |
| allow by a scoped link | that link's reserved identifier |
| allow by several policies | every one that permits, and no forbid |
| deny by a guardrail | the guardrails that forbid, not the link |
| deny by isolation | `tenant-isolation` alone |
| deny, nothing permits | no reason |
| deny, a policy failed | the policies that failed, each with its error |
| deny, the question refused | one reason, no `policy_id`, an error |

- A policy is named by its own identifier: a link, a `permit` or a
  guardrail by its GRN, not by its template, and a system policy by its
  file's name. The row for a link names the stored policy, which is why
  a reserved identifier tells it from a writer's `permit`.
- A deny names its forbids alone, so a link that would have allowed
  is not named.
- The order of the reasons is not stated. Cedar returns the
  determining policies as a set and the service does not sort them,
  so a caller compares them as a set.
- A sender's guardrail that denies a `message.send` to another
  organization is named `<organization GRN>/<policy GRN>`, as in
  `grn:root/iam/org/acme/grn:acme/iam/policy/<slug>`. The
  recipient's is named by its GRN, so two organizations naming a
  guardrail alike are two reasons.
- A question refused inside `Evaluations` is a deny with one reason
  whose `policy_id` is empty. The same question to `Evaluate` is an
  error status and carries no reason.
- What a reason does not carry: a statement's `sid`, and the
  attachment of a policy to a caller or a team. The platform's
  explanation is the policy's identifier and no finer, and a finer
  one is a decision of its own.

### Delivery

`serve api` runs the loop when `GARAM_POLICY_ADDR` is set, and only
then. It then requires `GARAM_POLICY_CA_FILE`, the PEM root the
service's certificate is verified against;
`GARAM_POLICY_SIGNING_KEY_FILE`, the platform's RSA key; and
`GARAM_POLICY_TOKEN_ISSUER`, the `iss` the service's
`POLICY_TOKEN_ISSUER` names. Setting the address without the rest
refuses to start. With none set nothing runs, and the process logs an
error at start if the feed is on, since nothing then delivers it and
the outbox grows with every write.

A pass is one transaction (`platform/internal/policyfeed/postgres`):

1. Lock the `policy_feed` row with `FOR UPDATE SKIP LOCKED`, so one
   replica delivers and the others skip. A feed that is off ends the
   pass.
2. Read up to 500 marks that are not set aside (see §Role links) with
   their generations, and in the same statement each entity's state
   through `policy_entity_state` and what each page's restriction says.
   No row is an entity the owners no longer hold, which goes out as a
   delete. They are read in the order they are sent: the restrictions of
   pages that are put on, every entity but a page, the pages from the top
   down with the pending ones above them, the shares and default roles,
   and the restrictions taken off
   ([ADR-0507](./adr/0507-a-page-with-a-scope-of-its-own-hangs-from-the-organization-in-the-policy-tree-and-the-feed-shuts-a-page-before-it-moves-it-and-opens-it-last.md)
   decisions 12 to 14).
3. Take the next value of `policy_feed_sequence` (migration 000068) and
   send every entity in one `ApplyEntityChanges` call under it, with a
   30 second deadline.
4. Delete each mark still at the generation read, and commit. A write
   landing mid-pass raised its mark's generation, so the mark
   survives and goes out at a higher sequence.
5. After the commit, tell the service by `RecordCarried` up to which of
   its numbers each organization was carried
   ([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
   decision 7). A failure there fails no pass, and a service of before,
   which has no such call, is left alone.

A failed call rolls the pass back and leaves every mark. The loop
polls every second, goes straight on after a full batch, and after a
failing pass waits twice as long each time up to 30 seconds. It logs
once when delivery starts failing and once when it recovers, and is not
part of readiness (ADR-0029).

**A refused entity is deleted.** The service refuses a change for its
own fault, as one that breaks a limit of the schema. The pass sends
that entity's delete under a second sequence, logs an error naming the
entity and the reason, and deletes its mark. A bad entity then denies
rather than decides on what it last said (ADR-0137). Nothing retries
it: a later write to the entity marks it again. An organization is the
exception: no delete is sent for it, since its policies would leave with
it, and the service keeps what it held (ADR-0422). The log line is the
only record of it, since its mark is gone; a refused link keeps its
mark and is read as §Role links says.

#### Reading the feed's standing

`/metrics` on `serve api` carries the feed's standing, from a
collector that counts the outbox at each scrape
(`platform/internal/policyfeed/metrics.go`), so each replica reports
the whole feed:

- `garam_policy_feed_outbox_marks{state="pending"}` is the marks the
  next pass reads. It grows while delivery fails or nothing delivers
  it, and a value that stays above zero is a feed that is not
  catching up.
- `garam_policy_feed_outbox_marks{state="set_aside"}` is the links the
  service refused for good. Any value above zero is a membership whose
  link the service does not hold; the rows say which.
- `garam_policy_feed_last_success_timestamp_seconds` is the Unix time of
  the last pass of this replica's loop that ended without a failure. A
  pass that found another replica holding the feed ends without one, so
  it counts, and the metric is absent on a replica with no loop and
  until the first pass. `time() - last_success` growing beside a
  growing `pending` is a feed that is failing, which the log's one
  "policy feed delivery failing" line also says.

A scrape that cannot read the outbox fails rather than reading zero.
With `GARAM_POLICY_ADDR` unset the two mark series are still served,
which is how an outbox that nothing delivers is seen to grow.

#### Role links

[ADR-0159](./adr/0159-role-links-follow-the-entities-in-one-pass-the-platforms-tables-win-a-failed-write-and-a-request-finishes-its-work-before-it-waits.md)
records the four decisions below. An organization membership is marked
as `Iam::RoleLink` (ADR-0159 item 4), whose id is the organization's
GRN, a space and the member's GRN (migration 000075). A
trigger marks it on every insert, delete and change of the role of an
`org_members` row, so a route written later is covered without a line of
its own, and the user's own mark on insert and delete stays. The
cascade of a deleted user or organization marks it as well.
`policy_role_link_state` reads the role a mark's membership holds, and
no row is a link to remove.

A pass sends its entities as above, then its links in the same
transaction, then deletes every mark (ADR-0159 item 1, which replaces
ADR-0146's "under the same sequence"). The policy service's link calls
carry no sequence, so a link is ordered by its name instead: one policy
per member and role, `grn:<org>/iam/policy/link-<role>-<hex of the
first 16 bytes of the SHA-256 of the member's GRN>`, since a policy's
identifier is a slug of at most 64 characters. A role held is
`CreatePolicy` (ALREADY_EXISTS is a link written already) and
`ActivatePolicy`, which is idempotent, with no writer and the
organization as resource and `Iam::User` as principal. The member's
other two roles' policies are then `DeletePolicy` (NOT_FOUND is a link
removed already). The role is written before the others go, so a role
that changes is never absent, and a failure between the two leaves the
member holding both until the next pass. A membership that ended is
all three deleted. A role changes by writing the new one and deleting
the old, since a policy with no writer refuses a new version.

**A request reads its own write.** After its last write and with no
transaction open, a request that wrote a membership wakes the loop
and reads the outbox every 50 milliseconds until no `Iam::RoleLink`
mark of that member is left (of any member of the organization, for
its deletion), then answers. At 5 seconds it answers 503 `unavailable`
with the reason `change_not_applied`, which the API discloses on a 503
for this code alone: the change is stored and is not yet applied
(ADR-0159 item 3). The mark stays and the loop applies it when the
service answers. Until then the **platform's tables win** (ADR-0159
item 2): the service holds the links it last
had, so a member added is not yet allowed and a member removed is not
yet denied, and a role changed is the old one's or both. The wait is on
the table, so another replica's loop ends it. With `GARAM_POLICY_ADDR`
unset there is no gate and no request waits, and nothing is fed, as for
the entities.

Three of the four requests cannot be repeated, so each finishes its own
work before it waits (ADR-0159 item 3), and the 503 names the
organization in `resource` (the GRN of the one created, joined,
registered into or deleted). At the bound:

- **Creating an organization** has created it and made the caller its
  owner. The client reads the organization from `resource` and does
  not create another: the identifier is random, so a repeat would
  make a second organization.
- **Accepting an invitation** has spent it and added the member. A
  repeat answers 409 `invitation_accepted`; the client reads the
  membership of `resource`.
- **Registering by an invitation** has created the account, its
  credential and its membership, spent the invitation and started the
  session, which the answer carries as `garam_session`. The person is
  signed in and goes on from `resource`; a repeat would meet a spent
  invitation.
- **Deleting an organization** has deleted it. The client does not
  repeat the delete, which would find it gone.

**A link the service refuses for good is set aside** (ADR-0160). A
write the service answers with `PERMISSION_DENIED` or
`INVALID_ARGUMENT` is not retried, because the request is a function
of the membership alone and is judged the same each time. Those two
codes are the whole list
(`platform/internal/policyfeed/grpc/links.go`); each rests on
`policy/crates/server/src/status.rs`:

- `PERMISSION_DENIED` (lines 115 to 121 and 167 to 170): the caller
  `platform` may not write this link, as where its identifier is held
  by a policy that is not the member's link (`Reserved`, below).
- `INVALID_ARGUMENT` (lines 130 to 138 and 183 to 197): the request or
  the policy is one the service refuses by its own rules.

Every other code, `UNAVAILABLE`, `INTERNAL`, `DEADLINE_EXCEEDED`,
`FAILED_PRECONDITION`, `UNAUTHENTICATED` and `NOT_FOUND` among them, is
a fault that may clear, so it fails the pass as before and the pass is
retried. A permanent refusal first removes the member's links of all
three roles, so a link the service would not write leaves the member
with none and not with the role it held before (a removal the service
refuses for the same reason leaves that link as it was). The mark is
then kept and recorded in the columns `set_aside_code`,
`set_aside_reason` and `set_aside_at` of `policy_outbox` (migration
000076), the pass goes on with the entities and links of the other
organizations, and the loop logs an error naming the member, the code
and the reason once. No pass reads a set-aside mark again. A later
write of the membership, and `garam policy-feed start`, mark it anew
and clear the record, so a repaired link is delivered again;
`stop` empties the outbox as for any mark. An operator reads the
record from the table:

```sql
SELECT entity_id, set_aside_code, set_aside_reason, set_aside_at
FROM policy_outbox WHERE set_aside_at IS NOT NULL;
```

A request waiting for a set-aside link does not wait out the bound: the
gate reads the mark's record and answers at once, 503 with the reason
`change_refused` (`policyfeed.ErrLinkSetAside`) and the same `resource`
as the bound's. It is a reason of its own because `change_not_applied`
says the loop goes on delivering the change and here it does not: the
client has nothing to wait for and does not repeat the request, and an
operator reads the set-aside link. The change is stored, and the
service holds no role for the member, who is denied there until the
membership is written again or an operator restarts the feed. This
fails closed, and it has a cost: a fault of the platform's own
credentials or configuration that the service answers as
`PERMISSION_DENIED`, or one that makes every link write malformed,
sets every link aside and so removes every member's role in the
policy service. `set_aside` in §Reading the feed's standing shows it,
and `garam policy-feed start` repairs it once the fault is mended
([ADR-0160](./adr/0160-a-role-link-the-policy-service-refuses-for-good-is-set-aside-and-the-members-links-are-removed.md)).

**The identifiers of a member's links are the platform's alone**
([ADR-0161](./adr/0161-the-platform-alone-writes-under-the-identifiers-of-a-members-role-links-and-only-that-members-link.md)).
The policy service reserves every identifier of an organization's
policies that opens `link-owner-`, `link-admin-` or `link-member-`.
The caller `platform` with no writer creates there a role link of the
identifier's role in organization scope, whose principal is the
`Iam::User` whose GRN's hash is the identifier's tail and whose
resource is the organization, and nothing else. It activates or
deletes there only a policy every version of which is that link. A
write naming a writer, the owner's included, and a scoped caller's,
is refused for every step. Each refusal is `PERMISSION_DENIED`, so
the platform's create of a link over a policy that is not it reads
`ALREADY_EXISTS` as written and its activation is refused, which
sets the link aside as above and leaves the member with no role. A
writer's refusal is recorded as a denial of the step's action
(`iam:policy.link`, `iam:policy.detach` for a removal), and the
platform's is not. A policy that holds such an identifier from before
is neither changed nor deleted by the service, and is removed by an
operator from the database.

**The identifier of a team's or a project's scoped link is the
platform's alone as well**
([ADR-0163](./adr/0163-the-platform-alone-writes-under-the-identifier-of-the-scoped-link-it-derives-from-a-groups-or-a-projects-roles.md)).
A group's or a project's roles are held on its own row
(`groups.roles`, `projects.roles`) and grant their actions to its
members on its own GRN, so the link the platform derives from them
has the team (`Iam::Team`) or the project (`Iam::Project`) as
principal and as resource, in team-or-project scope. The service
reserves every identifier of an organization's policies opening
`link-scoped-`, beside the three above. The identifier is
`grn:<org>/iam/policy/link-scoped-<role>-<hex>`, with `<hex>` the
first 16 bytes of the SHA-256 of five fields in this order: the
role's word, the principal's type and id, the resource's type and id,
each as its length in bytes (8 bytes big-endian) and then its bytes,
so two principals or two resources never share one. `grant` computes
it in one function, `scoped_link_policy`, and the platform recomputes
it. The caller `platform` with no writer creates there only a link
whose principal and resource are one team or one project and whose
identifier is that computation; it activates or deletes there only a
policy every version of which is such a link. Every other rule of the
paragraph above holds unchanged: a write naming a writer is refused
for every step, each refusal is `PERMISSION_DENIED` and a writer's is
recorded as a denial. A link in a team's or a project's scope that a
person writes through the console, with a user, a bot or another
team as principal, stays a named writer's under an identifier that
does not open `link-scoped-`.

**A group's and a project's roles are scoped links the platform
writes** ([ADR-0162](./adr/0162-a-groups-and-a-projects-roles-reach-the-policy-service-as-scoped-links-the-platform-writes-and-a-users-direct-roles-are-removed.md),
migration 000079). The outbox's third kind of mark,
`Iam::ScopedRoleLink`, has as its id the GRN of the group or the
project, which is the link's principal and its resource; the kinds are
the entity types, `Iam::RoleLink` and this one, each link kind read
through its own state function (`policy_scoped_link_state` returns the
owner's roles, each once, those the platform knows, or no row for an
owner the tables no longer hold). A trigger marks it when a group or a
project is inserted or deleted and when an update changes `roles`; a
write of the name marks nothing, and the entity's own mark is not
raised for a change of roles alone. A write that reorders the roles or
repeats one marks, though the state is the same; it is rewritten as
the same policies. A pass writes, after the member
links and by name under no sequence, the policy ADR-0163 names for each
role held, as `CreatePolicy` (`ALREADY_EXISTS` is a link written
already) and `ActivatePolicy` with no writer and team-or-project scope,
then deletes the policy of each of the three roles not held
(`NOT_FOUND` is a link removed already). A role removed, a role
changed and a deleted group or project are that one operation, and no
past state is read. A link refused for good is set aside as a member's
is, its owner's links of all three roles are removed, and the waiting
request is answered `change_refused`.

Creating and deleting a group or a project wait for its mark as the
membership routes do (`Gate.AwaitScoped`, the same bound and the same
two reasons). An update waits only when its body wrote the roles; one
that did not is answered at once, whatever mark of its owner is set
aside, since it asked nothing of the policy service. A write of the
roles is answered by what the service then says.

**A team's grant is a link the platform writes, under an identifier
reserved to it**
([ADR-0363](./adr/0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md),
migration 000177). A grant is a row of `group_grants`: a team, a
resource that is its organization or one of its projects, and one
role, `admin` or `member`, with who gave it and when; `owner` is a
person's alone. It is the link with the team as principal and that
resource as resource, in organization scope for the organization and
team-or-project scope for a project. The service reserves identifiers
opening `link-team-` beside the others above:
`grn:<org>/iam/policy/link-team-<role>-<hex>`, the `<hex>` computed
over the same five fields as a scoped link's, by
`grant::team_link_policy`. The caller `platform` with no writer
creates there only a link whose principal is a team of the
organization, whose role is `admin` or `member`, whose resource is the
organization or a project of it and whose identifier is that
computation; every other rule of the scoped link's paragraph holds.
Its mark is `Iam::TeamLink`, whose id is the team's GRN, a space and
the resource's GRN; a trigger marks it on
every insert, delete and change of the role of a `group_grants` row,
and the cascade of a deleted team or project marks it as well.
`policy_team_link_state` reads the role the grant holds, and no row is
a link to remove. A pass writes the role held and deletes the other
two, as for a member's link. `putGroupGrant` and `deleteGroupGrant`
are asked `iam:group.grant` on the organization, the part of
`iam:policy.attach` beside a role link's, and wait on their mark under
`Gate.AwaitMarks`. The Permissions page no longer offers the role
link; one written before stays a writer's policy.

**A team or a project reaches a person's bot only beside its owner**
(ADR-0363 decision 6). A registered bot is fed with a team or a
project as a parent only while its owner is in the same team or
project, so a team's grants and its own roles, and a project's, never
lift a bot above its owner; a bot the organization declares is fed
with its teams and projects whoever is in them. Only an active
registration is in a team, since ending one removes its memberships.
`policy_entity_state` reads the rule, and a trigger on `group_members`
and one on `project_members` mark each registered bot of a member who
joins or leaves a team or project that holds it, so the next pass
delivers its parents anew. `getMemberAccess` answers such an entry as
`ownerNotInTeam` or `ownerNotInProject`. A suspended member, and a bot
whose owner is suspended, is fed with no team or project (ADR-0366),
so a team's grant reaches neither until they are resumed, and every
entry is `suspended`.

**A person added to a team that holds a grant needs `iam:group.grant`**
(ADR-0363 decision 4). A member of a team holds every grant it holds,
so `addGroupMember` asks `iam:group.grant` on the organization, on
top of `iam:group.member-add` on the team, when `ListGroupGrants` of
the team is not empty. The rule holds for the caller adding themself
and for a bot as for a person, so membership cannot be a way to a role
the caller may not give. A team with no grant asks the first action
alone.

**A place in a team or project asks the evidence of its roles**
(ADR-0473 decision 4). `addGroupMember` and `addProjectMember` ask, by
role alone, the evidence of each role that comes with the place: the
`roles` of the team and of the teams above it, their grants, the `roles`
of a project one of them holds a grant on, and the role links that name
any of these. A worker's link takes the administrator's evidence. A
seat's right that is a team or a project is givable only with the same.

**A permit that names the place asks what it gives.** `PoliciesNaming`
says of each permit the actions it gives and on what. Where the giver
and who asked may already do all of it, by the policies as they are,
nothing more is asked; otherwise, and for a permit the service cannot
tell that of, the place takes `iam:permit.write` by role. One that asks
the request's context, leaves its actions or resources open, or names
them by a group or a kind cannot be told. What is given on everything
inside an entity is asked by role alone, and cannot be told where a role
does not reach each thing below or a guardrail may be on who gives. A
permit that names the place as a resource alone is not counted. The
actions no role gives a person who names no bot, as `iam:bot.host` and
`iam:message.send`, are asked as `iam:org.update`.

**A machine's identity asks what it holds.** Adding an app's key,
issuing an instance's registration token or an operator's key, and
writing an operator's delegation ask the same of what the identity holds
here: what a permit that names it gives, the actions an installation's
owner accepted, and the operations of the operator's current grant, or
of the one being written. An app's key holds what the app holds in the
organization, by itself and by its installation there.

**Writing a skill's text or its switch asks the administrator's
evidence** (ADR-0473 decision 4). Bots follow the text, so
`applyOrgSkill`, `changeOrgSkill` and `addPublicSkill` ask it by role
alone beside `iam:bot.configure`.

**Repeating a request that waited out the bound is safe.** At the
bound `Gate.AwaitMarks` answers 503 `change_not_applied` with the
change stored. `putGroupGrant` stores the same row again and changes
nothing more, `deleteGroupGrant` and `removeGroupMember` find nothing
to remove and answer as before, `addGroupMember` finds the member
already in the team; each raises its mark again and waits anew, so the
repeat is the way to wait longer.

Every other request that changes a fed entity waits as well, on the
marks its own write raised (ADR-0165): `Gate.AwaitMarks` reads each
by its kind's state function under one bound and answers at once for
none. These wait: creating an organization, deleting an organization
(on every mark its cascade raised, collected from its own transaction
by `policyfeedpg.Record` as the group's and the project's deletions
are), creating and deleting a group or a project, adding and removing
a member of either, registering and deleting an operator, writing and
ending an operator's delegation, granting and withdrawing a
consent, registration, accepting an invitation, the first sign-in
that created the user, and on the machine listener creating a managed
bot and admitting an enrollment of a new bot. A request
that raised several marks names them in one list, role links and
scoped links included, and waits under one bound. A repeat sign-in, an
admission that replaces an operator's bot (the store says which an
enrollment was by `EnrollmentResult.Replaced`), a rename and every
other write raise no mark
and answer at once, whatever older mark is set aside. A first sign-in
that created the user waits up to the bound and then redirects as on
success, logging the mark still pending: its session is set and a
redirect cannot carry a 503, and the first request that needs the user
in the service waits on the mark again. Registration and accepting an
invitation keep the 503. The machine process holds a gate with no loop (`NewObservingGate`) over the
same outbox, installed whether or not the feed is on: it answers when
the api's loop has delivered, at once with the feed off, and with the
feed on and no deliverer every create answers `503` at the bound for
good. The api's loop polls every second and backs off up to 30
seconds, so after a recovery a creation can still answer `503` for up
to that long. With the feed off no route waits, and an api with no
policy address has no gate; the machine listener's gate is always
there.

`garam policy-feed start` marks every membership, group and project
with the rest of the backfill, and so
do migrations 000075, 000079 and 000080 for a feed already on, each
raising a mark's generation if it is there, so running them again
rewrites the same policies and no second one. Migration 000079's down
leaves the scoped links already written, as 000075's leaves a member's.

**What stays when the feed is turned off and on.** `stop` empties the
outbox and the triggers mark nothing while the feed is off, and
`start` marks the entities and memberships that exist then. So a
member added, or whose role changed, while the feed was off is
written by the `start` that follows. A membership that ended while it
was off is not: nothing marks it and `start` enumerates live rows
only, so its link stays in the policy service and the member stays
allowed there. Nothing in the platform lists or removes such a link.
Before `stop`, end the memberships that are to end, and let the outbox
empty; after a `start` that follows a period off, an operator deletes
each link left by `DeletePolicy` as the platform with no writer, under
the id `grn:<org>/iam/policy/link-<role>-<hex of the first 16 bytes of
the SHA-256 of the member's GRN>` for each of the three roles (a
`NOT_FOUND` is a link not held). Migration 000075's down leaves the
links already written in the same way.

#### Consents

Removed by ADR-0321. Migration 000142 deletes `message_consents`,
marking each organization that held a half so the next pass delivers
its `Iam::Org` without them, and drops the table and its trigger;
`policy_entity_state` no longer returns `consent_ids`. The grant,
withdraw and read routes are gone.

#### Operator operations

A hosted operator's delegation is an attribute of its `Iam::Operator`,
fed as ADR-0146 §A states (migration 000078). `policy_entity_state`
returns `operations`, the operations of the operator's current grant
(the `operator_delegations` row with no `ended_at`), and the pass sends
them as `EntityUpsert.operations`. The relation stays the fact: the
attribute is read back from it at each delivery and holds no state of
its own.

The names are the wire form already. `operator_delegations.operations`
holds the ten `iam:` names of the policy service's Iam manifest
(`iam:bot.create` and the rest, since migration 000072), which are
the actions `Iam::Operator` is principal of, so nothing maps one to the
other. A test holds the platform's names to the manifest's list of ten.
A name stored that the service does not list as delegable is refused
whole by the service: the operator's entity is then deleted and logged
as any refused entity is (ADR-0140 item 11), and it denies.

An operator also sits in its organization's `Iam::OrgMembers`, beside
its `Iam::Org` parent. Tenant isolation permits a principal that is in
the resource's `org.members`, and the Operator schema declares the
operator in `OrgMembers` for that reason, as a bot is. No policy
grants anything by that membership, so it adds no authority.

No mark kind is added, because the attribute belongs to the entity the
outbox already holds. A trigger on `operator_delegations` marks the
`Iam::Operator` the row names on an insert, a delete and a change of
`ended_at`, which are the whole life of a grant: writing one, ending
one, replacing one (the end of the old and the insert of the new,
in one transaction) and the cascade that deletes them with an operator
or an organization. A delegation is thereby delivered as the operator's
`operations`, and an end as what then stands, none or the new set, from
the transaction that wrote it.

**Expiry is not fed.** `expires_at` is a moment, so a grant lapsing
writes no row and marks nothing, and the fed operations are those the
row holds whether or not it has lapsed. The platform still refuses an
ended or lapsed grant before it asks (ADR-0146 §A), because the
grant's time is its own: a lapsed grant that was not ended is in the
service with its operations until it is ended or replaced, which is
why no decision may rest on the attribute alone until the platform's
own round.

`garam policy-feed start` takes `operator_delegations` among the tables
it locks and marks every `Iam::Operator`, and migration 000078 marks
every operator for a feed that is already on, since each gains its
parent, so a delegation that existed before is delivered.

The write route and the end route of the browser-facing listener read
their own write as §Role links says, on the `Iam::Operator` mark of the
operator whose delegation changed: they wait until the outbox holds no
mark of that entity and answer 503 `unavailable` with
`change_not_applied` and the operator's organization in `resource` at 5
seconds. The grant is stored then, and a repeat with the same request
id answers as it did. The other writes of an operator (its details and
its control endpoint) do not wait. A later write that marks the same
operator keeps a wait going until the pass that delivers it.

An operator's authority is decided from that attribute: the minting of
an operation authority and the controller proof ask the policy service
read current, and the platform refuses an ended or expired grant before
it asks ([operators.md](./operators.md) §Delegated operation
authority).

#### Supervisors

garam keeps no supervisor ([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)), so the platform
feeds none, and since garam#3081 no manifest declares the type.
Migration 000080 fed one per registration
in `bot_supervisors` (ADR-0164); migration
`platform/migrations/000149_supervisors_removed.up.sql` marks every
current registration before it drops the table, so a feed that is on
delivers each as a delete once the outbox is next read, and then drops
the triggers on `bot_supervisors` and `bot_assignments`, the
supervisor's branches of `policy_outbox_track` and
`policy_entity_state`, and the `bot` the state answered. A
registration that had already ended was delivered as a delete when it
ended. With the feed off, `start` enumerates no supervisor, so an
entity delivered before the feed was stopped stayed in the policy
service as last delivered; policy migration
`policy/migrations/000007_supervisors_removed.up.sql` deletes every
supervisor and tombstone of one a store still holds. `EntityUpsert`
reserves field 6, the `bot` a supervisor held.
`platform/migrations/000160_supervisor_rows_removed.up.sql` deletes the
bots a supervisor held, and the triggers on `bots`, `group_members` and
`project_members` mark each one, so a feed that is on delivers its
delete ([garam ADR-0345](https://github.com/garamsh/garam/blob/a7fc959542f7a9155a47bf08e83b19160c139598/docs/architecture/adr/0345-the-bots-a-supervisor-held-and-a-supervisors-credential-events-are-deleted-and-the-credential-kinds-name-no-supervisor.md)).

#### Declared bots

A bot garam declares is fed as ADR-0189 makes it a principal (migration
000098): one `Iam::Bot` per live declaration of kind `Bot`, named
`grn:<org>/iam/bot/<declaration id>` after the organization of the
instance it is placed on, with parents `Iam::OrgMembers` and
`Iam::Org` and the `org` attribute. A tombstoned declaration's bot is
withdrawn. It joins no team and no project.

An organization grants a declared bot as it grants a bot, through its
iam-policies API: a role link at organization scope, whose `member` role
carries `codehub:repo.read`, or a permit naming the bot. The console's
role form offers the bots declared under the installations that host
them.

### The signer

`platform/internal/signer` signs the token each call carries under
ADR-0138's profile: RS256, `sub` `platform`, `aud` `policy`, `iss` from
`GARAM_POLICY_TOKEN_ISSUER`, a header of `alg`, `kid` and `typ`, and a
lifetime of at most 300 seconds. The delivery signs one per call with a
lifetime of 60 seconds. The key is PKCS#8 or PKCS#1 RSA of 2048 to 4096
bits, and its `kid` is its RFC 7638 thumbprint.

Loading a key, signing and producing the public JWKS are separate calls
(`LoadKey`, `Sign`, `JWKS`), so an issuer endpoint can reuse them. None
is built: the service reads its JWKS from a file, and nothing in the
platform writes it yet. `lib/policy-sdk-go` is the client of the
service's API, generated from `policy/proto` (ADR-0130).

[ADR-0137](./adr/0137-tenant-isolation-is-membership-and-the-policy-engine-fails-closed-on-any-evaluation-error.md)
revises ADR-0130 on isolation's form and the templates' scopes, and
makes any evaluation error a deny.

### A bot's policy

**Unbuilt, but for the principal**: a declared bot is fed to the policy
service, and the organization's role links and permits reach it
(§Declared bots under Delivery). Nothing reads its `spec.permissions`,
and no place is sent policies.
[ADR-0189](./adr/0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)
puts what a bot garam declares may do under one Cedar policy:

- **The principal is `grn:<org>/iam/bot/<declaration id>`**, and the
  resources it is decided on include `iam/tool`, `iam/model-provider`
  and `iam/workspace`, each declared in `iam.cedarschema` when built.
- **Its `spec.permissions` become its organization's policies for
  it.** A request that reaches garam, a brokered tool token among
  them, is an AuthZEN evaluation of the policy service.
- **garam sends a bot's policies to its place**, whose own Cedar
  evaluator decides the bot's calls there against the same schema. A
  bot run without garam has its `spec.permissions` translated into
  the same policies and decided locally.
- **There is no Connection resource.** A grant says which bot may use
  which external app connection with which scope. An external app
  connection is a record, not a resource: the organization's record of
  an external service's app garam brokers, which no policy names and
  which is not an `iam/installation` of a garam app
  ([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
  decision 1).

**Three actions for the email of bots**
([ADR-0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)).
`email.send` and `email.read` are asked of the bot, its owner and who
asked, and each role holds them. Holding `email.read` opens nothing by
itself: a person reads a bot's email only as the one responsible for it
or as one added by name, and a bot reads it only for them.
`email-domain.manage` is asked of the organization, is the owner's and
the administrator's, and takes a session.

## Policy document

Removed. The earlier engine read IAM-style documents of `Effect`,
`Action` and `Resource` and matched strings alone; no document of that
format is read or converted now
([ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)).
An organization's policies are the policy service's: role links,
`forbid` guardrails and `permit` policies, written in Cedar and
validated against the manifests under `policy/schema/`.

## Evaluation

The policy service evaluates. A decision is Cedar's: a matching
`forbid` denies, else a matching `permit` allows, else the answer is a
deny, and any evaluation error is a deny
([ADR-0137](./adr/0137-tenant-isolation-is-membership-and-the-policy-engine-fails-closed-on-any-evaluation-error.md)).

## Statement collection

No process collects statements now. The service reads memberships,
ancestors and role links itself from what the platform delivers
(§Delivery).

### Role-derived statements

The api server collects no statements. It once derived them per
request from the org tables and the target's roles; it now delivers
what those tables say to the policy service as entities and role links
(§Delivery) and asks the service, which holds the decision
([ADR-0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md),
[ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)).
What each role grants is `Role.Actions()` and `org.ActionsFor`, which
the role links carry.

Group and project roles reuse the org role vocabulary (`owner`,
`admin`, `member`), are assigned through the `roles` field of the
group and project create and patch endpoints, and are narrowed by
resource: a group `admin` administers that group and nothing else,
while an org `admin` administers everything the org owns. Unknown role
names grant nothing. Org membership stays the precondition for every
check: a group grant does not admit a non-member of the org. A user
holds no role of its own: the column that stored one, `users.roles`,
is removed
([ADR-0162](./adr/0162-a-groups-and-a-projects-roles-reach-the-policy-service-as-scoped-links-the-platform-writes-and-a-users-direct-roles-are-removed.md)).

A registered bot takes group and project roles the way the
organization's own bot does: from its request it is an `Iam::Bot` of
its organization's `Iam::OrgMembers`, while its registration is active
it is under each team and project it joined and holds the worker link,
and ending the registration, or its owner's leaving, removes those
memberships in the same transaction. The bot is decided as itself,
never as its owner
([ADR-0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md),
[ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)).

### Identity-derived statements

Removed. A machine identity's grant on its own organization, once a
statement the machine listener collected
([ADR-0024](./adr/0024-policy-decides-what-an-agent-sends.md)), is a
system policy of the policy service, and a send is asked of the service
about the sender and the recipient (ADR-0168) inside the sender's
organization. Across it the listener asks nothing (ADR-0321): it
admits a bot whose contact is public and refuses every other
recipient.

## Policy persistence

The platform stores no policy. The engine's `policies`,
`policy_versions` and `policy_attachments` tables and the notification
`garam_policy_change` are removed (migration 000081), and `CheckCurrent`
is removed with the engine's gRPC server. The policy service stores an
organization's role links, guardrails and `permit`s with their versions,
activation, roll-back and removal, and the platform relays the writes
(§Managing policies over HTTP). The down migration restores the three
tables empty; it does not restore a row.

## Managing policies over HTTP

**Writes of links, guardrails and permits go to the policy service.**
`/v1/orgs/{org}/iam-policies` creates, versions, activates, rolls back,
deletes, reads and lists an organization's role links, guardrails and
permits ([ADR-0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md)).
Each route authenticates the session and relays the call to the policy
service naming the caller as the writer, and the platform stores none
of the body: the service decides, read current, whether the writer may,
and its refusal is the answer (403, 400 or 503). A write it refuses
stores nothing. Only an owner writes a permit, because the service asks
`iam:permit.write` and `role-owner` alone holds it. The platform refuses
before asking a role link it derives from a membership, a user in
organization scope or a team or project linked to itself, so a user's
organization role stays the membership's.

**Loosening a guardrail asks the owner's role of who may be under it**
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
decision 5). On a deactivation, a deletion, a new version or a rollback
of an active guardrail, the service evaluates the `forbid` in part, with
the writer, the bot, its owner and who asked each as the principal and
the action, the resource and the context left open. Where it may match
one of them, the write takes `iam:org.delete` by role of all of them.
One that is on everybody takes no more than the write itself. A
condition that can no longer hold leaves a person alone even where
another side of it is not known, and one whose evaluation fails may
match.

**Who belongs to a team or a project is changed under the same rule.**
Before it adds or removes a member, or deletes a team or a project, the
platform reads what the parties would be once the rows were written, in
a transaction it rolls back, and asks the service
(`CheckMembershipChange`). Where a `forbid` may match one of them now and
what is left of it to be settled is not the same for them after, the
change takes `iam:org.delete` by role
([ADR-0497](./adr/0497-a-membership-change-passes-only-where-every-guardrail-is-on-its-parties-just-as-before.md)).
A team's move is not asked about: no entity says where a team stands
(ADR-0394 decision 17).

**A guardrail on a team or a project is not a hard limit on an
administrator.** An administrator makes another whom it does not cover,
and one who leaves the organization and joins it again by an invitation
holds no place they held. A limit that has to hold for administrators is
a guardrail on all people, or one that names the person.

**Deleting an app, an installation or an instance deletes no guardrail in
passing.** The purge takes the permits and role links that name what is
deleted, and the guardrails that are on it. Any other guardrail that
names it is judged as a deletion of that guardrail by whoever deletes;
where that is refused the purge removes nothing, and the refusal names
the guardrail. Where another organization's app is what ends, such a
guardrail stays.

**A policy the platform wrote says what it wrote it for.** A read of a
policy answers `managedBy`: `documents` for a page's share, `members`
for the role of a member, a group or a project and for a team's grant,
`bots` for a bot's worker and owner links, `clusters` for a `permit` an
installed connector was given. It is read off the identifier, whose
prefixes the platform alone writes, so nothing is stored for it, and a
policy a person wrote, named `p-`, has none. It decides nothing about
what the policy allows. The platform refuses, 409, a person's new
version, activation, rollback, deletion, rename or deactivation of a
policy that has one, before asking the service: its source writes it
again, which would undo a change without a word, and removes it, which a
deletion by hand would leave undone. The platform's own writes, an
install and an uninstall among them, go through the same client and are
not refused.

**A check stores nothing.** The policy service's `CheckPolicy` takes a
permit's or guardrail's text, or choices, asks the right a write asks,
runs the write's checks and answers the problems by place, the text
laid out, and choices only where writing them gives the same policy.
The platform relays it from
`checkIamPolicy`, holds one person to 60 checks a minute in each
replica, and keeps nothing of it
([ADR-0427](./adr/0427-the-policy-service-reads-a-permit-or-guardrail-into-choices-and-answers-them-only-where-writing-them-gives-the-same-policy.md)).

**A trial stores no policy and is recorded.** `TryPolicy` takes an
unstored text and one person or bot, action and resource, and answers
what is decided now and with the text in force, by the code a question
is decided with. It answers only about what the writer may already
read, one refusal covering everything else, and records the trial
before it answers. The platform relays it from `tryIamPolicy` within
the check's bound
([ADR-0430](./adr/0430-the-policy-service-tries-an-unstored-policy-with-its-own-decision-path-and-records-the-trial-apart-from-denials.md)).

**A stored policy is renamed and stopped, and several actions are asked
at once.** `ListPolicies` asked for bodies carries each default
version's body, when the policy changed and who wrote the version, to a
reader of `iam:policy.read`, within the size a gRPC client takes, a
document's access policy without its body where it is choices. One that
is not carries its body, which the platform reads and does not relay: it
answers `documentRule` where writing that sharing setting again gives the
same text
([ADR-0464](./adr/0464-a-list-says-what-a-sharing-settings-rule-covers-where-choices-cannot.md)).
`getIamPolicy` answers the same `documentRule`, read from the default
version by the same code, to a reader the service answers that version
to.
It and `GetPolicy` also
answer a guardrail or a permit as choices, a document's included, and
the one resource its head names, read once per process for each text
([ADR-0462](./adr/0462-a-list-answers-a-documents-rule-as-choices-and-names-the-resource-a-rule-is-on.md)).
`GetPolicy` answers
when each version was written, which `getIamPolicy` relays as
`createdAt`.
`RenamePolicy` and
`DeactivatePolicy` ask what the kind's writes ask and refuse the
platform's own; a deactivated policy is a draft with its versions. A
rename's record keeps the name before and the name given, which the
audit read answers as `name_from` and `name_to`; the service refuses a
new name past 100 characters and cuts an older one at 100 in the record.
The platform relays them in `listAuditRecords` as `nameFrom` and
`nameTo`.
`TestPermissions` answers up to 20 actions for one person or bot on one
resource by the stored policies, with a draft also as if it were in
force, held and recorded as a trial is, and names the policies behind a
decision to a reader of `iam:policy.read`. An answer that does not name
the actions asked, in their order, is an internal error. The platform
relays them from `listIamPolicies`, `renameIamPolicy`,
`deactivateIamPolicy` and `testPermissions`. A name a person gives a
policy, at its creation or by a rename, is stored without the space
around it, holds 1 to 100 characters and no control character. Each
action a test asks counts as one against the check's bound. An answer
keeps apart a caller who may not be told the policies, which carries no
`policies`, from a denial no policy made, which carries an empty one
([ADR-0456](./adr/0456-the-policy-service-renames-and-stops-a-stored-policy-and-answers-several-actions-at-once.md)).

**The earlier engine's policy endpoints are removed.**
`/v1/orgs/{org}/policies` and its versions, activation, rollback and
attachment operations are gone from the browser listener, the
specification and the SDKs
([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)),
and so are the `policy_document_*` reasons they raised. The engine, its
store and its tables are removed too (ADR-0177). The search of policies
and the deletion's count read the policy service's list through the
relay (#1990).

**The audit record is read the same way.**
`/v1/orgs/{org}/audit-records` relays the policy service's record of
policy writes and denials naming the caller as the reader, and the
service decides `iam:audit.read` on the organization, which `owner`
and `admin` hold and `member` does not
([ADR-0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md),
[audit.md](./audit.md) §The policy service's record).

**Three actions are divided into parts** ([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
decision 18). `iam:org.update` is `iam:org.edit`,
`iam:connection.manage`, `iam:trust-policy.manage` and
`iam:plugin.manage`; `iam:org.invite` is `iam:org.invitation-manage`,
`iam:org.member-role`, `iam:org.member-suspend` and
`iam:org.member-remove`; `iam:policy.attach` is `iam:policy.link` and
`iam:group.grant`. Each operation asks a part, and writing the roles of
a team or a project asks `iam:group.grant` or `iam:project.grant` beside
the action it asked already, naming that one as `asked_before`. The
policy service asks a version stored before the division by the action
its operation asked then, and keeps in `policy_versions.divided` which
a version is. A version stored since writes `==` of a divided action as
`in` it, so it covers the parts. A token's scope naming a divided action
holds its parts, and `checkPermissions`, its explanation and the list
of holders answer yes to the name where every part is allowed. The
evidence of an administrator's role stays `iam:org.update`.

The `iam:policy.create`, `iam:policy.read`, `iam:policy.update`,
`iam:policy.attach`, `iam:policy.detach` and `iam:policy.delete`
constants live in `platform/internal/org`. `owner` and `admin` grant
`iam:policy.*`; `member` grants none, so reading a policy is an admin
action. The policy service holds no entity for a policy, so the
platform asks it an `iam:policy.*` question on the policy's
organization, as the service decides a write to a policy, and a
caller's question naming the policy is answered that way
([ADR-0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)
item 7).

The console reads and manages an organization's policies through the
relay to the policy service, and manages no attachment and creates no
old-engine document
([ADR-0073](./adr/0073-the-console-manages-policies-and-their-attachments-under-permissions.md)
is superseded in part). [web-app.md](./web-app.md) §What it serves
states what the console presents. No operation answers the policies
naming one subject.

**A rule's write is undone by its reverse** (ADR-0473 decision 10).
`UndoWrite` takes the ID `ListAccess` answers a write by, and switches
the rule on or off again or moves its default back. Under the
organization's lock it refuses a rule that has a later write or no longer
stands as the write left it, asks what the reverse asks, and records the
reverse with the two records naming each other. An undoing, an undone
write, a write that changed nothing and a record from before migration
000017 are not undone. `ListAccess` answers `undoable` by the same
condition and the same questions, asked of the reader and recording no
denial, and takes no lock for it. The platform's `undoOrgChange` calls
`UndoWrite` for a rule's line.

## Policy attachment

Removed. A policy attached to a user, a bot or a group, and the
obligation that a caller establish the subject's organization before
asking, belonged to the earlier engine (ADR-0008, ADR-0025, ADR-0038).
In the policy service a grant names its principal, a guardrail is a
`forbid`, and tenant isolation is a system `forbid` that membership of
the resource's organization lifts, so no caller establishes it
(ADR-0137, ADR-0146 item 7).


## A decision for a bot

**Built in the policy service; no caller sends an actor yet.** Until
then a bot is the one principal of its request, decided by its role
links and its organization's policies (ADR-0351).
[ADR-0362](./adr/0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
keeps those as the bot's limit and adds the owner's side, and
[ADR-0367](./adr/0367-the-policy-service-takes-context-actor-before-the-schema-decides-an-organizations-side-by-tenant-isolation-and-records-a-denials-actor.md)
decides where each part is read.

- **Two questions, permitted where both permit.** A caller sends the
  token's `sub`, the owner, as the subject and the bot as the
  contract's `actor`, which AuthZEN's binding reads from
  `context.actor` before the schema reads the context. The service
  evaluates the action on the resource with the owner as principal and
  again with the bot, against the same stores, and denies where either
  does. An allow names the permits of both sides, a deny the reasons
  of each side that denied. The actor never reaches Cedar's context.
- **An actor is a bot garam issued for.** Its `type` is `bot`, its id
  a bot's GRN, and its `iss`, where it names one, the issuer the
  service verifies tokens against; any other refuses the question.
  An actor naming no `iss` is read on its type and id alone. For an
  outside service the bot is the caller its registration names by the
  bot's GRN. `platform/internal/policydecision` sends one as
  `Question.Actor`, which no route fills yet.
- **The actor is trusted as far as the caller's authentication.** The
  service does not check that the bot is the subject's: its store holds
  no owner of a bot. The exchange checks the pair when it issues the
  token (ADR-0362 decision 4); the policy service's own check waits for
  the bot records to carry their owner.
- **An organization as owner** is permitted what lies inside it: its
  side is that the resource's organization is the subject, decided
  beside Cedar and naming `tenant-isolation` when it denies, so the
  schema does not admit `Iam::Org` as a principal. An organization as
  a subject with no actor, an `Iam::Org` or an outside service's
  caller named by an organization's GRN, is refused as a principal the
  action does not apply to (ADR-0167).
- **A question about a bot keeps the bot as its subject**: the
  desktop's check of what an organization allows a registered bot
  (ADR-0248) asks the limit alone.
- **A denial's record names the actor** (§The policy service's record
  in [audit.md](./audit.md)).
- **A bot reads whom it can write to**
  ([ADR-0394](./adr/0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)).
  `role-worker` holds `iam:org.member-list`, `iam:bot.read`,
  `iam:group.read`, `iam:group.member-list` and `iam:presence.read`. The
  contact routes ask them of the owner and the bot for each entry, as
  probes, and answer no count. A bot is asked `iam:message.send` on each
  bot besides. A team the caller may not read adds nothing to what is
  found, and mail to a bot the caller may not write to is 404. A seat's
  address, `grn:<org>/iam/seat/<id>`, is no entity: what is asked is
  asked on the bot in it, and no role link names one
  ([ADR-0409](./adr/0409-a-contact-is-matched-and-placed-by-the-teams-its-caller-may-read-and-a-bot-it-may-not-write-to-is-not-found.md)).
- **Mail to a team is asked of the team and of the bot that would
  receive it**
  ([ADR-0412](./adr/0412-who-may-add-a-teams-members-says-who-reads-its-mail-and-mail-with-no-contact-stays-with-who-received-it.md)).
  A bot is asked `iam:message.send` on the team and a person
  `iam:group.read`, and one refused is told 404. Of a bot that would
  receive, `iam:bot.read` is asked for the writer; between two bots
  `iam:message.send` is asked both ways besides, each with whom it acts
  for. These are probes, asked again at every list, taking and answer,
  and one denied passes the bot over with nothing said. An answer to a
  bot is asked of that bot as mail to it is.
- **A team may stand under another, and the policy service is not told**
  (ADR-0394 decision 17). `policy_entity_state` answers no parent team,
  so a role or a share given to a team reaches its own members and none
  beneath. Moving one, and naming who receives its mail, ask
  `iam:group.member-add` on it beside `iam:group.update`
  ([ADR-0412](./adr/0412-who-may-add-a-teams-members-says-who-reads-its-mail-and-mail-with-no-contact-stays-with-who-received-it.md)).
- **A personal bot under an errand**
  ([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)).
  The policy service holds no entity for a personal bot and goes on
  refusing it as an actor. A token that names an errand is asked as the
  person, for the route's action and for `iam:document.errand` on the
  page, and is held to the errand's row, its pages and a closed list of
  routes, read on each request. `role-owner`, `role-admin` and
  `role-member` hold `iam:document.errand`, which an organization
  forbids to keep its pages from members' own bots, or turns off whole
  with the switch `errands`. A page is read under it only where every
  reader of the task's page may read it, and a write is made only where
  its readers may read every page the conversation has read, but for
  what the owner let that errand have, for the readers they were shown.
  The owner answers in their own session, and is asked
  `iam:document.read` and `iam:document.errand` of a page they let it
  read. The platform compares them by the pages' shares, lists and
  links. Where the organization has an active permit or guardrail that
  is no page's share, the platform asks for each reader, 1,000 at most,
  and where there are more no page is covered. It learns of one by
  `AnyPolicyDecides`, a yes or a no that the policy service gives the
  platform alone and that no route passes on.
- **Decided, not built: a task has actions of its own**
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
  decisions 8 to 10). `iam:task.read`, `iam:task.write` and
  `iam:task.errand` are asked of the organization, and who is in the task
  decides the rest, an administrator like anybody. The four roles hold
  the first two, and the worker not the third. A forbid of a
  document action that reaches every page is written again for tasks
  before they open, and one on a page or a folder is not. An errand's
  token takes the first two for its own task alone.
- **What a bot's seat gives the next bot is asked of who confirms it**
  ([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
  decision 5). Each entry is asked by the question its own route asks,
  when it is confirmed and when the member accepts. The active policies
  that name the last bot are read by `PoliciesNaming`, which the policy
  service answers the platform alone and for one organization: a role
  link among them is an entry that can be given, and a permit or a
  guardrail is listed by its name to who may confirm rights.
- **Decided, not built: what lets a bot manage other bots**
  ([ADR-0392](./adr/0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md)).
  Each of a bot's switches is a permit for that bot alone under the
  prefix `manage-`, which the platform writes with no writer and every
  caller is refused, as a page's shares are under `doc-`. The route
  reads the switch's row as well, so off holds before the feed has
  carried it. `iam:bot.switch`, `iam:bot.give`, `iam:bot.permit`,
  `iam:bot.delete` and `iam:bot.manage-stronger` join the `Iam`
  manifest, held by the owner and the administrator; making, changing
  and naming a bot keep the actions there are. A person sets a switch
  holding `iam:bot.permit` and the switch's own actions, and a chat with
  a bot that has one on, or a task given to it, asks the person for
  `iam:bot.permit` and all that its switches' acts ask.

**Decided, not built**
([ADR-0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)):
in work that somebody gave the bot, an automation or a wait, each who
asked is asked beside the owner and the bot, at every operation that
takes a bot's token. Who asked is read from the run the token names.

## A bot on the browser-facing listener

**Decided, not built: a bot manages its organization by permission
alone**
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)).

- The managing routes read their caller by one function: a person's
  session, or a bot with its owner from a delegated token. An errand's
  token and a registered bot's own credential are refused.
- Every question is asked of the owner and the bot, the writes of the
  policy service and the evidence of a role among them.
- Who gives a role, a place in a team or project that holds one, or a
  permit, is asked for it by role, a person as a bot. A role given to a
  team or project by a grant or by its `roles`, a place in one, and a
  seat's right of a role, a team or a project ask those roles' evidence,
  and a skill's text or switch asks the administrator's; a place that a
  permit names asks what the permit gives; the rest is not built. Where a permit
  names the team, or a machine's identity holds something, it is enough
  to be permitted that already. Who a guardrail is on, by its conditions
  as by its names, does not loosen it but by the owner's role.
- For an organization's bot who asked is a third the question is asked
  of, in a chat, on a task and in an automation, for a read as for a
  change. garam finds them by the turn or task it handed out.
- `iam:org.invite`, `iam:policy.attach` and `iam:org.update` are divided
  so that inviting, a member's role, suspending, removing, a team's
  grant, a role link, connections, the trust policy and plugins are
  given apart. A version of a policy stored before is asked as before.
- What is the owner's (`iam:org.delete`) is asked with the permits left
  out and takes a session alone. Both are built: every question of it
  leaves the permits out, a permission check's among them.
- The question and the write are one step under the organization's lock,
  with the count of ADR-0392 decision 5. This is built for members,
  teams, projects and invitations
  ([organizations.md](./organizations.md)). It waits for the marks of the
  memberships it rests on and for no page's, and what takes a right away
  waits for none.

This replaces, for what manages an organization, what ADR-0123 decided
below.

**Unbuilt.** The api server admits a session alone today and refuses
a non-member before it asks.
[ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
admits a bot presenting a browser token
([machine-identity.md](./machine-identity.md) §Browser tokens), and
decides it in the earlier engine's terms, which the policy service
replaces:

- **Its authority is the policies that reach it**: the grants naming
  it or a team holding it. A bot no policy reaches can do nothing
  there.
- **The membership check becomes an organization check.** The path's
  org must be the one the bot's GRN names.
- **A floor no policy lifts.** Before the service is asked, a bot
  is refused every operation outside its own organization, and
  `issueOperatorKey`, `createInvitation` and `mintOperationAuthority`
  inside it. Policy writes, group
  membership and deleting the organization are left to policy, which
  a `forbid` naming the bot bounds. The floor is a system `forbid`
  under ADR-0130.

## Components

The platform holds no decision component. `platform/internal/authz` is
removed, and with it `Statement`, `Evaluator`, `PolicyCache`, the
store, the change listener and the two gRPC servers (ADR-0177). What
decides is the policy service, and what the platform holds of it is a
client, the delivery and the relay:

| Component | Responsibility |
|-----------|----------------|
| policy decision client | enforcement, `checkPermissions`, the holders list, the lists and the explanation ask the service through it (ADR-0171, ADR-0172, ADR-0174); wired by `platform/internal/cli/serve.go` and, for a send, by `platform/internal/cli/machine.go` (ADR-0168) |
| `currentDecision` (`platform/internal/cli/authority.go`) | delegated operation authority and the controller proof, asked read current, sending the actor, the action and the object and nothing else (ADR-0146 items 14 and 15) |
| the outbox and its loop | deliver entities and role links (§Delivery) |
| the relay | writes of policies and the audit record (§Managing policies over HTTP) |

`list_visibility.go` asks the service for each object of a list in one
`Evaluations` call, as ADR-0115 asked the earlier engine's `CheckBatch`.

## Roles vs policies

| Concept | Storage | Update cadence | Where it runs |
|---------|---------|----------------|---------------|
| Role | Postgres, `org` tables, delivered as role links | frequent | the policy service decides on the links |
| Policy | the policy service's store | rare; audited | evaluated per request by the service |

Roles are data. Policies are rules. Keep them on separate update
channels.

## Explain

The explanation is the policy service's `Evaluate` asked as a probe,
and its reasons name the policies that decided
(`permission_explanation.go`,
[ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md),
[api-surface.md](./api-surface.md) §What decides the rest). The earlier
engine's `Explain` RPC is removed.

## Constraints

- Resource-based policies (attaching a policy to a resource) are
  deferred; identity-based only (ADR-0008).
- The earlier Rego/OPA direction is superseded (ADR-0002), and no Rego
  source is in this repository. The WIP that ADR calls reference
  material is at a path outside it, so nothing here preserves it.
