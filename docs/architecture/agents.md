# Agents

**The resource this document describes is being renamed to "bot"
([ADR-0179](./adr/0179-garam-renames-agent-to-bot-and-agent-means-the-harness.md)).** "Agent" will mean the
harness a bot uses. This document and the code it describes use
"agent" until the migration lands.

How the migration runs is decided and not built
([ADR-0203](./adr/0203-the-agent-to-bot-rename-rewrites-stored-grns-and-keeps-old-names-only-where-another-repository-reads-them.md)).
Stored `iam/agent` GRNs and policy text are rewritten to `bot`, after
which an old GRN is refused. `iam:bot.*` becomes `iam:bot.*` and
`iam:bot-template.*` becomes `iam:bot-template.*`, with no alias;
`iam:bot.read` merges into `iam:bot.read`. `platform/internal/agent`
merges into `platform/internal/bot`. The machine API's agent routes and
the token lifetime setting keep deprecated aliases; the token prefixes
and the `Garam-Execution` header do not change.

Autonomous identity, provisioned outside garam (ADR-0012). Implemented
by `platform/internal/agent`.

garam issues no agent or supervisor a certificate, and every agent's
writes wait for an activation
([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
garam keeps no template of its own and no browser `operatorGrn`
([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)).

| Type | Responsibility |
|------|----------------|
| `Agent` | actor owned by an org; carries the state the operator reports about its pod and the state it reports about itself, separately |
| `Assignment` | what holds an agent — an operator, or a PC's supervisor (ADR-0082, ADR-0315) — and the epoch that binding holds |
| `Service` | records the state each party reports (ADR-0053), and mints an agent's tokens for the operator or supervisor holding it (ADR-0100) |
| `ExecutionService` | what a lifecycle authority does to an agent's execution — creates a managed agent, activates a generation, deactivates it, inspects a forwarded token and a generation, and recovers the credential lineage (ADR-0077, ADR-0078) |
| `ExecutionStore` | the execution row every agent has, its activations and its credential lineage, written under the row's lock (ADR-0080), and a managed agent's creation, which opens its lineage |
| `ManagedCreation` | an agent the hosted control service created: its GRN, the controller and epoch of its first assignment, the `iam:bot.create` reference and request identifier that authorized it, and the lineage it was born into |
| `Enrollment` | an administrator's approval of a standalone host, or a member's of their own PC as the host of the bot a request they accepted created: the hash of the host's bootstrap secret, its request identifier, the agent and supervisor GRNs it binds, the assignment a replacement expects, the bot request a member's approval names, and the public result once spent (ADR-0082, ADR-0315) |
| `Supervisor` | a PC's current supervisor registration: the one agent it holds, the isolation its host reported, and the member whose PC it is where a member approved it |
| `StandaloneService` | how an administrator approves a host, withdraws an unspent approval and revokes a supervisor, each decided from current authority; how a member hosts, reports the isolation of and gives back the bot of a request they accepted, decided from the request and the membership as they stand; and the revoke of a removed member's hosts; it signs nothing |
| `SupervisorService` | how a host spends its approval for its supervisor's credential, and how that supervisor exchanges it for tokens (ADR-0100) |
| `StandaloneStore` | approvals and registrations, written after the execution row's lock wherever an assignment or an execution changes |
| `MemberAuthorizer` | decides a user's authority from current state, as approving, withdrawing, revoking and spending need |

garam mints an agent's GRN and never changes it, so which operator runs
the agent is a relation a reassignment moves rather than part of the
identity. That GRN must name an agent of the organization that owns it:
ADR-0014 rests tenancy on its organization segment, so the domain
refuses a pairing that disagrees rather than trusting its callers, and
the schema refuses it again where nothing routes around it. An
assignment stays inside that organization and names an operator
(ADR-0015) or the agent's own supervisor (ADR-0082), which the schema
alone decides; an operator route compares the operator on the row, so
none reaches a supervisor-held agent. This domain reads no operator
record of its own and addresses an operator by GRN. Every assignment
raises the
epoch, and a state report is accepted only at the current one — the
operator a reassignment replaced reports nothing about the agent it
lost. When each state began and the changes of state are the database's
([ADR-0243](./adr/0243-an-agent-records-when-each-reported-state-began-and-its-changes-of-state-in-the-database.md)):
`provisioning_since` and `runtime_since` move only when a state changes,
and `agent_events` holds one row per change, both written by a trigger on
`agents`, so a report that repeats a state moves neither; the trigger stamps a
change with the database's clock and keeps an agent's newest 100 events
([ADR-0244](./adr/0244-an-agents-event-history-is-kept-to-its-newest-hundred-and-stamped-by-the-database-clock.md)).
An agent is never an organization member (ADR-0014), so nothing
here references `users`.

`Service` is what an operator or a supervisor does to the agents it
holds. What an operator reports about the agent's pod is accepted only
for an agent assigned to that operator at the current epoch (ADR-0053):
comparing the operator on the row is the epoch fence, and the tenancy
check too, since a GRN carries its organization. An agent's token is
minted only for the operator or supervisor holding it at the current
epoch, and only inside a lineage its lifecycle authority opened
(ADR-0100). A caller that is not an operator is refused, except where
an agent reports its own runtime state: that is bounded by the
identity the request proved rather than by an assignment, and runs
the execution fence first, so the call carries its activation's token
([machine-identity.md](./machine-identity.md) §Generation and lineage).
A lost credential is replaced by the control service's recovery
(§Separated execution).

garam holds no definition of an agent
([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)):
what an agent runs is its control service's or its host's.

An agent may carry a name, which is the organization's word for it
and nothing an operator reads
([ADR-0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)):

- **On the record.** `agents.name` is optional, trimmed and 1 to 100
  characters (`NameMaxLength`).
- **At creation.** The hosted control service may give one on
  `managed-enrollment.v2`'s creation or `agent-enrollment.v1`'s
  managed binding. Each keeps the name it was asked for beside the
  request, so a retry asking for another name, or for none where the
  first asked for one, is a conflict. A replacement binding carries no
  name, since the agent it moves keeps its own.
- **Renamed.** `Store.Rename` sets or clears it under
  `iam:bot.rename`, checked on the agent's own GRN, and moves nothing
  else, the agent's `updatedAt` included.
- **Shown.** Where an agent has no name, the console shows its
  identifier in its place.

`Store` answers `Service` and, org by org, the read the browser-facing
listener serves people: an organization's agents and the assignments
holding them, each a batch read rather than one per agent. An agent no
operator holds contributes no assignment, so the two lists are not one
length. Both aggregates are data carriers whose fields are exported, so
the store that reads them back lives in
`platform/internal/agent/postgres` beside the execution, admission and
standalone stores, and the domain package imports no driver (ADR-0069).

Signing happens through the `RequestSigner` seam the composition root
satisfies from `platform/internal/ca`, so the two domains still
cooperate through `grn.GRN` alone and this one never holds key material.
The HTTP surfaces are the machine listener — where the operator reports
the pod and the agent reports itself, each on a route of its own and
neither reaching the other's fact (ADR-0053) — and the browser-facing
one for the organization's members, which reads the agents and writes
none: an agent is created through an operator's control service or by a
host's enrollment. The queue a message reaches an agent
through is the messaging domain.

What an agent is built from is the operator's, and garam holds no
value of it. The images an agent's Pod is built from and the size of
the volume it keeps state on are named by flags that Garam Agent
Operator's `cmd/main.go` declares
([`garamsh/garam-agent-operator`](https://github.com/garamsh/garam-agent-operator)),
which is authoritative for what every agent that operator constructs
is built from. Read at
[`2d795f5f562c8d3509a443288c6531c01a92458f`](https://github.com/garamsh/garam-agent-operator/blob/2d795f5f562c8d3509a443288c6531c01a92458f/cmd/main.go),
when the repository was named `gagent-operator`, they were
`--agent-image`, `--agent-copy-image`, `--agent-tools-image` and
`--agent-storage-size`; that list is the reading at that commit and not
the operator's current set.

The boundary is drawn by what each side can check rather than by what
either owns. An image reference is a fact about a registry some cluster
can reach — a mirror, an air-gapped copy, the pull secret that admits
it, the network policy in front of it — and garam observes none of
that: ADR-0012 keeps it from dialing into a cluster, so a digest
entered here would be a claim garam has no way to test and whose
failure, at deploy time, it would never see. The operator does not test
one either; it takes the reference as given and leaves it to the API
server to refuse on the object, which is the first party in the chain
that can. garam is on no part of that chain. Sherlock
([`garamsh/sherlock`](https://github.com/garamsh/sherlock)) stated the
same boundary from the agent's own side, for the tool set it loads, at
`internal/config/config.go:79-82` in
[`eeea6a9cafef6742593a37d3a6baac1dd66cc98b`](https://github.com/garamsh/sherlock/blob/eeea6a9cafef6742593a37d3a6baac1dd66cc98b/internal/config/config.go#L79-L82),
read when the repository was named `gagent`.

Nothing in garam requires a version or a capability of an agent today.
Such a requirement is the one thing on this boundary garam could
properly make, because what its own machine contract needs is a fact
garam holds rather than one about somebody's registry. ADR-0079 accepts
one: each interservice contract works with the adjacent supported
release of its peer in both upgrade orders, and unsupported semantics
are refused by name. None of it is built, so garam still publishes no
release of that contract and no compatibility window (ADR-0049).

## A bot garam declares

**Its GRN, its token exchange and its identifier space are built
(#2049), its mailbox (#2075) and its principal in the policy service
(#2191); its policy from `spec.permissions` and the agent records' move
are not.** A bot placed
on an instance by a declaration
([bots.md](./bots.md)) is an IAM principal of its own
([ADR-0189](./adr/0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)):

- **Its GRN is `grn:<org>/iam/bot/<declaration id>`.** It shares the
  `iam/bot` identifier space with the agent records ADR-0179 renames,
  so a declaration whose identifier names an existing agent's id is
  refused 409 (`bot.ErrDeclarationIDHeldByAgent`). An agent
  created later under an identifier a declaration holds is not yet
  checked; the rename's migration checks it, and refuses to run over an
  identifier both already hold (ADR-0203).
- **Its connector obtains its token** by an RFC 8693 exchange at the
  machine listener's token endpoint, with the connector's own token as
  the actor. The token lives at most an hour, is opaque, is held as a
  hash, and is bound by DPoP to the key of the bot's process, which
  signs a proof the connector carries (ADR-0191, #2078). A tombstoned
  declaration stops the next exchange
  ([machine-identity.md](./machine-identity.md) §A declared bot's
  token).
- **One Cedar policy decides what it may do**, from its
  `spec.permissions` ([authz.md](./authz.md) §A bot's policy). Until
  that is built, the organization grants it by role link or permit
  ([authz.md](./authz.md) §Declared bots).
- **Its messages reach its process by a long poll the process opens
  with its token** (ADR-0194, #2075), from the queue every agent's
  messages are in ([messaging.md](./messaging.md) §A bot's mailbox).
- **A bot declared at its place** has no garam identity and no garam
  token. Whether it gets one is open, as garam-bot left it.
- **Its place becomes an instance** of an app whose installation the
  organization's owner granted `iam:bot.host`, and placing it is
  `iam:bot.place` on that instance
  ([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
  decision 10, [apps.md](./apps.md), [bots.md](./bots.md)). Both are
  built.

## Acting on the browser-facing listener

**Unbuilt.** Today an agent reaches the machine listener alone, and
the browser-facing one serves people.
[ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
lets an agent call it, and the garam CLI, as itself:

- **`Service` mints the token.** The agent's assignee asks
  `mintAgentToken` for one whose audience is the browser API, beside
  the agent's garam and control-service tokens, under the same
  assignment, epoch and lineage rules. The live-token bound per agent
  grows to three audiences' worth.
- **It stays a non-member.** The agent is decided on the policies
  that reach its GRN and its groups, holds no role, and is never
  written to `org_members`
  ([authz.md](./authz.md) §An agent on the browser-facing listener).
  Decided, not built: [ADR-0146](./adr/0146-the-platform-decides-through-the-policy-service-which-stores-an-organizations-policies-and-holds-its-role-links.md) replaces the attached
  policies with the system tier and the organization's `permit`s
  and guardrails, which the agent's GRN and groups reach.
- **It cannot extend itself through that listener.** It reaches no
  operation that issues an operator key, an invitation or an
  operation authority, or approves an enrollment, so it creates no
  agent and mints no credential there
  ([api-surface.md](./api-surface.md) §An agent on the browser-facing
  listener).
- **How the token reaches the agent** is its assignee's: the Operator
  hands it over as it hands over the agent's other tokens, which is
  the Operator's to build.

## Common managed and direct enrollment

**Built for both placements, over two wires.**
[ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)
sets one admission contract, `agent-enrollment.v1`, in place of
separate managed/standalone identity models. That wire admits managed
placement. Direct placement is admitted by an administrator's
standalone approval that names it, spent under
`standalone-enrollment.v2`
([ADR-0111](./adr/0111-a-directly-attached-runtime-is-activated-by-a-one-agent-host-authority-on-the-generation-it-reports-and-its-store-lock.md),
whose Errata record that the wire is this one). §Separated execution
and §A PC's supervisor describe the older cohorts, which stay served.

- **What is built.** The hosted control service prepares an approval
  under a member's `iam:bot.create` reference, then admits the agent
  it binds; `platform/api/machine.yaml` §prepareAgentEnrollment and
  §admitAgentEnrollment are authoritative for the wire and the
  refusal reasons. Credential delivery is `mintAgentToken` and
  activation `activateAgent`, unchanged. `AdmissionService`
  (`platform/internal/agent/admission_service.go`) holds both stages. It
  admits managed placement alone, and refuses direct placement with the
  reason `direct_placement_gated`, permanently: a direct agent's
  authority is an administrator and a one-agent supervisor, never an
  operator.
- **A managed replacement rests on `iam:bot.replace`.** An owner's or
  administrator's reference names the agent, the assignment it is on
  and the controller it moves to, and the hosted service's grant
  covers both controllers
  ([ADR-0107](./adr/0107-a-managed-replacement-is-authorized-by-an-agent-replace-reference-naming-the-agent-its-assignment-and-the-controller-it-moves-to.md)).
  The approval records the expected assignment and, spent, the epoch
  and lineage the move wrote; the agent keeps the managed creation
  that made it, if any. The reference stays current at the
  assignment the replacement writes, so a retry is answered and an
  agent replaced before it ever ran starts on it.
- **One admission write.** Admitting an identity is one store
  primitive, `admit`
  (`platform/internal/agent/postgres/postgres_admission.go`), which
  `agent-enrollment.v1`, `managed-enrollment.v2` creation and standalone
  spending each call: a new agent fenced from birth with its first
  assignment, or a move from exactly the expected assignment into a new
  lineage, which a managed replacement and a standalone one share. An
  `agent-enrollment.v1` admission also records the managed creation row,
  so one reference creates one agent under either managed contract and
  its first activation carries that reference as a `managed-enrollment`
  creation's does.

- Provisioning and enrollment are separate. A managed runtime is
  provisioned by the Operator; a direct runtime may already be running
  independently. Connecting it requires neither an Operator record
  nor a Kubernetes workload.
- Both use the same approval, identity admission, token delivery and
  activation stages defined in ADR-0102 §Common agent enrollment. The
  differences are the approval's authority and placement: the hosted
  service's delegation/controller proof/member reference, or an
  administrator-approved one-agent connector using the supervisor
  registration/authorization shape. A direct connector has no
  organization-wide operator powers and never enrolls peers.
- New admission mints one stable GRN, starts fenced with an assignment
  epoch and lineage and activates no writer. Replacement preserves
  that GRN and compares the expected assignment before raising the
  epoch and replacing the lineage. Retry returns the same public
  binding; changed intent conflicts, superseded placement refuses.
- The assignee delivers/refreshes short-lived agent API access; the
  lifecycle authority establishes writer ownership and activates the
  reported generation. A directly connected runtime's authority must
  establish that ownership too; unverifiable ownership stops protected
  Garam work without asserting a second writer is safe. Existing
  execution locks and recovery permissions remain.
- The runtime owns memory, replay state, identity/generation reports
  and trusted message issuers. Its connector owns narrow Garam API
  access and delivery; no Operator PEM or Garam message-signing key
  enters the runtime or workspace. Admission grants no Sherlock
  command/channel permission ([messaging.md](./messaging.md)).

**Direct placement's admission is built, and garam runs no direct
host.** A direct approval is spent under `standalone-enrollment.v2`,
whose spending registers the supervisor for the one agent and calls
`admit`, as every spending does; garam places, registers and fences it
as it does a managed agent. The supervisor's attach mode, which read a
runtime's status and forwarded its activation, went with the
standalone runner (ADR-0328, superseding ADR-0111's host half). A
member's PC hosts its bot under this placement (ADR-0315), and how the
desktop runs it is the bot's own record (bot ADR 0099).

A standalone spending's retry re-issues the supervisor's credential
(§A PC's supervisor); an `agent-enrollment.v1` retry answers the
recorded binding and re-issues nothing.

## Tokens in place of certificates

**Built for an agent's operator, a standalone host's supervisor, the
control service's contracts and the adapter.**
[ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)
replaces an agent's certificate with a short-lived token, and the
token is the one credential an agent presents: garam issues no agent a
certificate
([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
The adapter reads its tokens from files
([adapter.md](./adapter.md) §Token mode), and a supervisor's own
credential is §A PC's supervisor'.

- **The assignee mints, at the current epoch.** `mintAgentToken`
  answers an operator, or a standalone host's supervisor presenting its
  own token and naming no audience, for an agent assigned to it now and
  no other,
  which is ADR-0015's rule. The token names that assignee and epoch
  and the lineage the agent's execution holds, read under the
  execution row; it is admitted only for an agent whose lifecycle
  authority opened a lineage, inside it.
- **Every request reads it against both as they stand.** The token's
  row is joined to the agent's assignment and execution, so a
  reassignment or a recovery refuses it from the next request, on a
  connection already open too, and the execution fence admits a
  protected write on the token's serial only in the same terms
  (`platform/migrations/000039_agent_tokens.up.sql`). A fenced agent's
  calls carry their activation's token in a `Garam-Execution` header of
  its own, since the agent token takes `Authorization`.
- **It lives an hour by default**, configurable from twenty minutes to
  a day, and its start is backdated by a minute, so a database whose
  clock trails the minting process finds it current at once. A mint
  voids nothing; an agent keeps its newest five tokens per audience and
  its newest ten in all, and an audience is an operator the
  organization registered, so naming more audiences widens nothing. An
  agent holding a token is minted the next by its assignee.
- **A mint and an operator's deletion each wait on agent tokens in one
  statement, which takes them in `token_hash` order; an organization's
  deletion takes them in its cascade's order and waits on none** (#1434;
  `platform/internal/agent/postgres` `Store.MintAccessToken`,
  `platform/migrations/000047`).
  - A mint holds the agent's execution row `FOR SHARE`, records its
    token, whose foreign key holds the audience's registration, and
    then deletes in one such statement every token past the two bounds
    above, the expired ones included. It waits on the audience's
    registration holding no token but its own.
  - Deleting an operator holds every agent token naming it as
    audience, in that order, before `platform/migrations/000041`'s
    cascade deletes them.
  - Deleting an organization holds its agents' execution rows, then
    its operators' registrations, each in byte order, before its
    cascade: the order a mint takes an execution row and then an
    audience's registration in. The cascade then deletes the agents'
    tokens through `agent_executions` in its own order, and no other
    writer holds one: a mint holds its agent's execution row, which
    the deletion already holds.
- **A token shown to a hosted operator is forwarded, not presented.**
  The assignee may mint one naming the control service as its
  audience; garam accepts it on no route, and the control service
  forwards it on activation and execution introspection under
  `execution-fence.v2`. garam reads
  that token's row as it was minted, requires it to name the agent and
  the caller as its audience, and hands its serial and dates to the
  execution fence: a token of an earlier epoch or lineage, or an
  expired one, is answered fenced while its row is kept, and not proven
  once a mint has swept or trimmed it; either way it may not act.
  Deleting the hosted operator takes the tokens shown to it
  (`platform/migrations/000041`).
## Separated execution

**Built here is garam's half of four parts: managed creation (below),
the controller proof
([operators.md](./operators.md) §Controller proof), the generation fence
([machine-identity.md](./machine-identity.md) §Generation and lineage),
and garam's holding no agent definition (below), which is garam's
alone and built.** The
adapter this repository ships reaches the fence through the lifecycle
authority, never directly: it asks that authority to activate the
generation beside it and carries the token it is answered with
([adapter.md](./adapter.md) §Activation and runtime status); it
introspects nothing. The Operator control service's use of managed
creation is garamsh/garam-agent-operator#211 and #218's, per #1167.
Acceptance with the Operator control service and the adapter is
unverified and tracked in #1157. The rest is the accepted
target of ADR-0077 and ADR-0078. Product implementation is tracked
in #1157.

- **Desired runtime values and templates leave garam.** The Operator
  control service is their one writable managed source and the cluster
  controller pulls from it; a standalone host keeps its own. The GRN
  and the assignment stay here (ADR-0077).
- **garam holds no agent definition** ([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
  Migration 000058 drops `agent_definitions` and the staged cut-over's
  table, deletes every agent whose execution was in legacy mode, the
  rows that depend on it going by cascade while messages stay, and
  drops the execution row's mode. It refuses, each by an exception
  naming what it found, a definition or a cut-over of an agent not in
  legacy mode and a delegation holding no operation but
  `agent:cutover`.
- **garam keeps no template of its own** ([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)). The templates
  ADR-0088 retired read-only and did not import are dropped with their
  table by migration 000057, which refuses to run while one is held; a
  new agent starts from a template the control service published.
- **A managed agent is created by request, not by claim.** The control
  service presents a member's `iam:bot.create` reference and the
  request identifier it binds; garam rechecks the reference from current
  state before it creates or answers an earlier creation, and reads no
  lifecycle authority to create. The identity, its first assignment to
  the bound controller, its execution and the creation record are one
  transaction (migration 000030), so a failure leaves no agent, and the
  same reference answers the same GRN and epoch while the agent stays
  where its creation put it. The control service presents its token
  under `managed-enrollment.v2`; creation opens the agent's lineage,
  and its controller then mints the agent's tokens in it (§Tokens in
  place of certificates).
- **A managed agent is fenced from birth.** Its execution starts
  fenced, with no activation, in the lineage its creation opened, so
  none of its writes is admitted until a lifecycle authority activates
  a generation, and the one credential predicate (ADR-0080) admits only
  a token minted in that lineage at the current assignment
  (`platform/migrations/000059`). Recovery replaces a lost credential.
- **A generation is what an assignment does not fence.** Beside the GRN
  and the epoch, every agent has one execution row recording its
  active generation and its credential lineage. A lifecycle
  authority activates a generation after proving it owns the writer;
  the execution credential cannot activate one, and a report activates
  nothing. The machine listener checks the generation per request
  (`machine-identity.md` §Generation and lineage), and every write it
  protects takes the row's
  lock in its own transaction, which is what orders a replacement
  against writes already admitted (ADR-0078, ADR-0080). A restart is a
  new activation, not a new credential; a revision still pending
  carries a durable `iam:bot.configure` reference, rechecked fresh,
  and one the runtime already applied needs none. A managed agent's
  first activation carries its own creation's reference or such a
  configure reference, and an activation carrying no reference is
  refused until one has succeeded; the creation reference starts that
  first generation and no later one.
- **The browser API answers the generation last activated.**
  `getAgent` and `listAgents` answer `generation`: the most recent
  activation's, read from the execution row's latest activation, whether
  it still admits the agent's writes or has since ended. It is absent
  for an agent never activated. It says what garam last activated, not
  what is running: whether that generation is current is the machine
  listener's introspection to answer.
- **Applied configuration is the runtime's report**, at its GRN, epoch,
  generation and desired revision, kept apart from what the Operator
  rendered or provisioned. The Operator control service holds it; garam
  only answers whether that epoch and generation are current, and a
  report activates nothing. A missing or stale report is unknown, never
  success (ADR-0078).
- **Execution authority is a scoped, expiring delegation plus a
  high-trust permission**, both checked fresh before a pending revision
  activates (ADR-0078).
- **A lost credential is recovered for the same GRN**, replacing its
  lineage and fencing the old one, rather than by recreating the agent
  (ADR-0078). It is built: the control service presents an
  administrator's `iam:bot.recover` handoff for the exact request
  body, in a `Garam-Operation` header under `execution-fence.v2`. It
  answers what may have been taken rather than what was lost: it signs
  nothing, ends the lineage and opens the next, so every token minted
  before it is refused from the next request, on a connection already
  open too, and the assignee mints in the new one. It answers the GRN
  and the new lineage, records the request against its body's digest,
  and a retry answers that lineage again.

## A PC's supervisor

**garam's half is built, and the desktop's hosting is its one client.**
A PC that hosts an organization's bot enrolls a supervisor under
`standalone-enrollment.v2`: the desktop's `internal/hostedbot` keeps
each hosting, and `garam-desktop/internal/account/bot_request_host.go`
spends the approval on `enrollStandaloneAgent` (ADR-0315). garam ships
no host runner of its own: `garam standalone`, `garam copy-memory` and
the supervisor's containers are removed (ADR-0328), and the route
keeps its name.

- **The host's request is approved before it is spent.** The host
  generates a bootstrap secret before it asks, and keeps it with a
  request identifier; the approval binds the secret's hash and that
  identifier to one organization, host name and agent, expiring within
  a day, and binds no key (ADR-0118). A member approves their own PC
  by accepting the organization's bot request (ADR-0315); the
  browser-facing `approveAgentEnrollment` is an administrator's, on
  `iam:bot.enroll` read from current state (ADR-0082), and the console
  no longer offers it (ADR-0328). An identical approval retry answers
  the same binding; a withdrawn or expired one is not revived.
- **Spending is one transaction and retryable.** The host presents the
  secret and its request identifier; the approver's authority is read
  again, and a new agent is written with an execution fenced from
  birth in a lineage of its own and its first assignment to the
  supervisor (migration 000031). Two identical first spendings queued
  on one approval create one agent and answer the second with the same
  one. Withdrawing and spending one approval serialize on its row.
- **The host is answered a credential, not certificates** (ADR-0100).
  A spending signs nothing: it registers the supervisor and answers a
  credential garam keeps only the hash of, beside the garam server
  root (`platform/migrations/000042`). An identical retry, while the
  registration still holds the agent, re-issues it under the approval's
  row lock, and the credential answered before goes with every token it
  was exchanged for; garam keeps no audit trail of that or of any other
  void. The supervisor exchanges the credential for hour-long tokens on
  `exchangeToken`, mints its agent's tokens for garam alone, and on the
  execution routes forwards the agent token it minted for garam; that
  form is a supervisor's alone, since it is the assignee and the
  lifecycle authority at once, and an operator forwards a token shown to
  it. A revocation or a replacement ends the registration, and every
  read of the credential or a token joins a registration that has not
  ended.
- **The supervisor activates its own agent and nothing else.** On the
  execution routes it is authorized by its current registration, its
  being the agent's assignee and current policy, read per request; it
  holds `iam:bot.activate` alone. Its registration is read again under
  the execution lock beside the assignment, so an activation queued
  behind a revocation or a replacement is refused rather than
  installing a token. Its first activation rests on the approval,
  where a managed creation's needs its reference. It reaches its own
  identity, those three execution routes and its agent's token mint,
  and nothing else:
  `ConfineSupervisors` in
  `platform/internal/machineapi/standalone.go` refuses every other route
  at the router, so a supervisor posts, claims and reads no message and
  acts on no operator route. Every collaboration route admits through
  the one fence.
- **Replacement and revocation are an administrator's.** A replacement
  approval names the supervisor and epoch it replaces and, spent,
  reassigns the agent at the next epoch, ends the former registration
  and activation and moves the agent to a new lineage under the same
  GRN; an older approval of the replaced assignment then refuses.
  Revocation ends the registration, the activation and every unspent
  approval for the agent under the execution lock. An expired
  supervisor or agent credential is recovered the same way; nothing
  recovers it without an administrator.
- **A replacement answers the activation its successor names.** The
  new supervisor's first activation must name the agent's most recent
  activation, and a host whose supervisor never activated has no
  record of it. The spending records it as the execution lock found it
  (`platform/migrations/000053`) and answers it as
  `replacesActivationId`, a replay the same one.
- **The approval names the placement.** A member's hosting is
  `direct`, a bot the PC runs itself (§Common managed and direct
  enrollment); `standalone`, the default of an administrator's
  approval, named the supervisor's containers, which nothing runs since
  ADR-0328. The spending answers the placement.
- **An organization lists what it approved and registered.**
  `listAgentEnrollments` answers every approval, pending, spent,
  withdrawn or expired, and `listAgentSupervisors` every registration,
  active or revoked, with its host, agent, epoch and the latest
  activation of its agent at that epoch. Both are paged like any list
  and decided on `iam:bot.read` from current state, as the writes
  beside them are. The store reads them into summary types
  (`platform/internal/agent/standalone.go`, `EnrollmentSummary` and
  `SupervisorSummary`) with no field for a secret's hash, a request
  digest or a credential, so no listing can answer one.
  `platform/api/machine.yaml` §standalone is authoritative for the wire
  and `standalone-enrollment.v2`.
