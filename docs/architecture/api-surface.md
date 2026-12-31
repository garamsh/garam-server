# API Surface

What garam serves to a caller outside it: which listeners exist, what
admits a caller to each, and what the file describing each one is
authoritative for.

## Contents
- What it is
- The surfaces
- Authentication and enrollment profiles
- What admits a caller
- What decides the rest
- The registry
- A bot on the browser-facing listener
- The issuer's endpoints
- What a specification is authoritative for
- What nothing checks
- Stability and deprecation
- Where a change to a surface lands
- Not decided
- Decisions this rests on

## What it is

garam answers on more than one listener, and which one a caller reaches
decides what authenticates it, what authorizes it, and which file says
what it may ask for. The split follows what a caller reaches and
authenticates as rather than what a process contains
([ADR-0019](./adr/0019-machine-openapi-spec.md)). That split is what
this document holds.

It describes no operation. garam's `api/openapi.yaml`,
`api/machine.yaml` and `bot/api/cluster-connection/v1alpha1/openapi.yaml`,
read at the garam version `platform/go.mod` pins
([ADR-0333](./adr/0333-garam-server-is-the-private-repository-of-what-runs-on-our-servers-and-takes-garam-by-pinned-version.md)),
are the source of truth for those
([ADR-0004](./adr/0004-openapi-first-api.md), ADR-0019,
[ADR-0186](./adr/0186-the-cluster-connection-routes-are-served-from-the-interfaces-own-specification-vendored-at-a-pinned-commit.md)), the chart at
`deploy/charts/garam/` is authoritative for the address each process
listens on and for what may stand in front of it
([ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)),
and a fact one of them already answers is named here rather than
repeated. A second copy is a second thing to keep true.

## The surfaces

| Surface | Served by | Described by | A caller reaches it as |
|---|---|---|---|
| Browser-facing HTTP | `garam serve api` | garam's `api/openapi.yaml` | a signed-in person, through the web app's same-origin `/api/*` rewrite (ADR-0009) |
| Machine | `garam serve machine` | garam's `api/machine.yaml` | an operator or a bot presenting a token garam issued (ADR-0100, ADR-0118) |
| Cluster connection | `garam serve machine`, on the machine listener, under `/cluster-connection/v1alpha1/` | `platform/api/cluster-connection/v1alpha1/openapi.yaml`, garam-bot-operator's, vendored (ADR-0186) | a connected cluster's connector, an instance of `garam-bot-connector`: registering with no token, then presenting an instance's token (ADR-0184, ADR-0192) |
| Probes | every serve command, and the web app; `serve api` on its metrics port | no specification | anything that can open the port (ADR-0021, ADR-0023, ADR-0426) |
| Metrics | `garam serve api` and `garam serve machine`, each on a second port (`GARAM_METRICS_ADDR`) | no specification | anything that can open the port (ADR-0426) |
| Webhooks | `garam serve api`, at `POST /v1/webhooks/{webhook}` on its listener | `openapi.yaml`, `receiveWebhook` | whoever holds the secret of a person's webhook, such as GitHub, with no session or token: the signature of the body is what is checked; reached through the console's `/api` proxy ([users.md](./users.md) §Webhooks of a person's automations) |
| Mail events | `garam serve api`, at `POST /mail/sns` on its listener, where mail event topics are configured | no specification | Amazon SNS, posting a message it signed for a topic garam names; reached through the console's `/api` proxy ([ADR-0359](./adr/0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)) |

The first two are separate processes
([ADR-0017](./adr/0017-machine-process.md)), and neither may call the
other. A watch spans them both — opened on the browser-facing listener,
fed on the machine one — and Postgres is the crossing rather than a
request between them
([ADR-0027](./adr/0027-a-watch-crosses-processes-through-postgres.md)).

No garam process dials a caller. A bot is reached through a queue it
polls, never by garam opening a connection to it
([ADR-0012](./adr/0012-agent-operator-model.md),
[ADR-0013](./adr/0013-agent-messaging.md)), which is why every rule
below is about what garam admits rather than about what it reaches.

## Authentication and enrollment profiles

**Built in part.** [ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)
adds a standard client-assertion exchange and a common bot admission
contract. The exchange, the OAuth `Bearer` alias, key issuance and
`agent-enrollment.v1`'s managed placement are served. Nothing admits
direct placement: `agent-enrollment.v1` never did (ADR-0111), and the
standalone approval that did is gone with its supervisor
([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)).

- `machine-token.v2` is `exchangeClientAssertion`, `POST /oauth/token`
  on the machine listener: RFC 7523's client assertion parameters, the
  client credentials grant and RFC 6749's token and error responses.
  garam's `api/machine.yaml` §exchangeClientAssertion is authoritative
  for its wire. `machine-token.v1`'s exchange and mint are unchanged.
- The `Bearer` alias resolves the same opaque access tokens as
  `Garam-Token`, with the same per-request reads and the same refusal
  of a second `Authorization` header (`machine-identity.md`
  §Asymmetric Operator exchange). It changes no execution or operation
  header.
- `issueOperatorKey`, `listOperatorKeys` and `revokeOperatorKey` on
  the browser-facing listener answer a private PEM once and public
  metadata thereafter; no secret is read back
  ([operators.md](./operators.md) §Issued PEM identity).
- `agent-enrollment.v1` is `prepareBotEnrollment` and
  `admitBotEnrollment`, served to a token alone, whose managed and
  direct cases differ by placement; it allocates no workload and
  activates nothing, and only managed placement admits. Its refusals
  name a `reason`. Direct placement's is `direct_placement_gated`, and
  it is permanent: the browser's approval that admitted a direct bot
  is removed ([garam ADR-0335](https://github.com/garamsh/garam/blob/630cecfaeb9b6ee520dee80031823327748cb7d6/docs/architecture/adr/0335-an-organization-asks-no-member-for-a-bot-and-an-owner-applies-to-register-their-own.md)). Managed
  enrollment keeps its approval bindings, retry behavior and refusal
  semantics.

[bot-records.md](./bot-records.md) §Common managed and direct enrollment owns
admission; [operators.md](./operators.md) §Issued PEM identity owns
registration/key custody. Message issuer publication stays ADR-0101's.

## What admits a caller

**Browser-facing.** The `garam_session` cookie, which is a server-side
row keyed by the token's hash
([ADR-0005](./adr/0005-server-side-sessions.md)). Signing in mints it,
either through a redirect provider — Google, and Apple, whose answer
arrives by a form post that `POST /v1/auth/callback/{provider}` turns
into the `GET` callback
([ADR-0044](./adr/0044-the-development-only-sign-in-provider-is-removed.md),
[ADR-0235](./adr/0235-apple-is-a-provider-whose-form-post-callback-continues-as-the-get-callback-and-whose-subjects-are-its-own.md))
— or against a password garam verifies itself, which is an endpoint
rather than a provider
([ADR-0041](./adr/0041-a-password-is-garams-own-credential-verified-by-argon2id.md)).
Starting a login, by `GET` or by the `POST` that names where it lands,
its callback, the provider list, reading an invitation, registering
an account from one, signing in with a password, and the device
grant's code and token requests carry no credential. Which operations
those are is read from garam's `api/openapi.yaml` rather than
remembered: an operation carrying `security: []` opts out of the session
requirement, cookie or bearer, the file applies to every other one. The
login write rate is bounded at the store
([ADR-0030](./adr/0030-the-login-write-rate-is-bounded-at-the-store.md)),
and starting a login or asking for a device code is bounded by client
as well
([ADR-0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)).
The same session is accepted as `Authorization: Bearer <token>` wherever
the cookie is, which is how the CLI presents its own, and a request
carrying an `Authorization` header is read by that header alone. A request of an
unsafe method that the cookie authenticates is taken from its own origin
alone and answered 403 `other_site` otherwise, checked once around the
listener, so every route is held
([ADR-0435](./adr/0435-a-write-a-session-cookie-authenticates-is-taken-from-its-own-origin-alone.md)).
A registered bot's own credential is refused while its owner is suspended
or the bot is switched off, on every route that takes it
([ADR-0362](./adr/0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 9), and once its owner began a run of it, since it names none
([machine-identity.md](./machine-identity.md) §The run a bot's token is
for). The CLI
obtains its session by the device grant: requesting a device code and
polling the token endpoint carry no credential, and approving a code is
done on a session. Issuing is bounded at the store as a login state is,
and a poll earlier than its code's interval answers `slow_down`
([ADR-0120](./adr/0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md);
[sign-in.md](./sign-in.md) §The CLI's session). A callback that finds no
live record of the login it claims to complete is refused as
unauthenticated
([ADR-0028](./adr/0028-oauth-state-is-a-server-side-record.md)). Reading
an invitation (`GET /v1/invitations/{token}`) admits on the token alone,
because possession of it is the whole claim
([ADR-0006](./adr/0006-invitation-tokens.md)). It answers the
organization's identifier and name, the role and whether the invitation
is pending, accepted or expired, which is what accepting it would
reveal, and nothing about who invited or who belongs. An unknown token,
one revoked
([ADR-0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)),
and one whose organization is gone, answer the not-found body the accept
operation answers. The request line, and the `url.path` of the request's
trace span, name the route pattern rather than the path, so the token
reaches neither the log nor an exported span.

**Machine.** A token, presented as `Authorization: Garam-Token
<token>` or `Bearer <token>`, and nothing else: the listener asks for
no client certificate
([ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md),
[ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md),
[ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
An operator exchanges a client assertion its key signed for a one-hour
token at `exchangeClientAssertion`. A bot's token is minted by its
operator at `mintBotAccessToken` and read against the bot's current
assignment and lineage. The token is read on
every request, beside the registration, key or assignment it rests on,
so a deleted operator, a withdrawn key, a reassignment or a recovery is
refused from the next request on a connection already open
([machine-identity.md](./machine-identity.md) §Tokens). One route is
outside that: a bot's process presents its token as `Authorization:
DPoP` with a proof of its key at `pollBotMailbox` and
`ackBotMailbox` alone, which read
the token themselves
([ADR-0194](./adr/0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md),
[ADR-0205](./adr/0205-a-bot-acknowledges-its-last-message-by-a-call-of-its-own-that-claims-nothing.md),
[machine-identity.md](./machine-identity.md) §A declared bot's token),
and no other route accepts it. The read is
bounded by a ten-second deadline, past which the request is answered
unavailable rather than held. A request
presenting a token in more than one `Authorization` header is refused,
and a token minted for another audience reaches none of garam's
operations. No session and no user row exist on this listener. What an
admitted caller may do is decided after that (§What decides the rest);
the lifecycle routes and the controller proof read the caller's token
dates and record again for their decision. An operator reaches the
listener on the same terms a bot does
([ADR-0015](./adr/0015-operator-identity.md)).

Beside the token, a fenced bot's execution token travels in a
`Garam-Execution` header of its own, and an operation authority or
reference in a `Garam-Operation` header, since the token takes
`Authorization`. Every versioned contract on this listener is served
under one value, and a request naming none or another is refused naming
that value.

**The listener asks for no client certificate**
(`platform/internal/machine/listener.go`), so a handshake completes for
every caller, and what authenticates a request is the token it presents.
A request presenting none carries no identity, and a token that proves
nothing leaves its request with none and the reason beside it; every
operation but the few below refuses a request that carries none. Which
operations opt out is read from garam's `api/machine.yaml` rather than
remembered: `getMessageSigningKeys` carries `security: []`, as an
operation on the browser-facing listener does, and is authenticated by
nothing, because what it answers is public: the keys a
verifier anywhere checks garam's signature on a message with
([ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)),
read at the issuer followed by `/message-signing-keys`.
`exchangeClientAssertion` carries it as well, and is authenticated by
the client assertion in its body, refusing an `Authorization` header
beside it
([ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)).

Why a token did not authenticate is written to the listener's own log
and nowhere else: what crosses the wire says only that the token was
not accepted, and nothing about which organizations exist. A token
that resolves nothing is recorded as ordinary traffic; a read that
could not be made is recorded as an anomaly.

**Each handler makes that refusal itself, and a test is what makes it
true of every route.** `platform/internal/machineapi/identity_test.go`,
in
`TestServer_TheExemptRoutesAreTheOnlyOnesAnUnauthenticatedCallerReaches`,
is authoritative for that: every operation garam's `api/machine.yaml`
declares except `GET /message-signing-keys`, `POST /oauth/token`, `POST /oauth/introspect` and the bot's mailbox
answers `401` naming the missing identity to a caller carrying none,
sent from the same client those answer, so what admitted those was the
route rather than a listener
that had stopped checking. The routes it sends to are derived and not
listed — read off the registration `make gen` writes from that
specification, and held against the operation count of the generated
interface — so an operation added there arrives in the test with no case
added by hand, and one added without the guard fails it. That derivation
is the whole of its value: read as a fixture the test is a handful of
paths someone chose, and a route added unauthenticated would read as one
nobody thought to cover rather than as one this already covers.

**No standalone host enrolls or authenticates any more.** The
approval of a host and its spending for a supervisor's credential are
removed
([garam ADR-0335](https://github.com/garamsh/garam/blob/630cecfaeb9b6ee520dee80031823327748cb7d6/docs/architecture/adr/0335-an-organization-asks-no-member-for-a-bot-and-an-owner-applies-to-register-their-own.md)),
and so are the supervisors enrolled before, their credential and its
exchange ([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)).

**`registerOperator` writes the record and issues nothing.** An
operator enters by a key that `issueOperatorKey` issues on the
registration
([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)).

**`getOperator` and `updateOperator` read one operator and change
its name and description**, on `iam:operator.read` and
`iam:operator.update`
([ADR-0074](./adr/0074-an-operator-carries-a-name-and-description-and-the-console-gives-it-a-page-of-its-own.md)).
The identifier is the path's and not a field, so the update moves no key
or token.

**`getBot` and `listBots` answer the generation garam last
activated for each bot**, on `iam:bot.read`, beside the assignment
that holds it; [bot-records.md](./bot-records.md) §Separated execution states what
the field does and does not say.

**No operation serves a bot definition or names a bot**: garam
holds neither ([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
**No operation serves a template of garam's own**: they are gone
([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)). `iam:bot-template.read` authorizes reading the templates the
control service publishes, on the organization.

**`deleteOperator` is on the same listener and is the one operation
here that stops a machine identity.** It removes the organization's
record, which the machine listener reads on every request, so the
operator's token is refused from its next request
([ADR-0070](./adr/0070-an-organization-deletes-an-operator-and-the-record-it-withdraws-is-what-that-operator-authenticated-on.md)).
It is authorized on `iam:operator.delete` rather than on the action the
other two take, because registering grants nothing and this withdraws
what an operator runs on. It answers 204. No operation on
garam's `api/machine.yaml` deletes an operator: an operator does not
delete itself.

**Delegation and operation authority are versioned routes on both
listeners** (ADR-0078). The browser-facing listener grants, reads and
withdraws a hosted operator's delegation, sets and clears its control
endpoint, and mints a member's request-bound authority — for a read
or a template publication, bound to the exact request target as well
as the body (#1170), including `iam:operator.read` for what the Operator
reports about the organization's operators (#1374); the machine
listener answers that authority
and its durable reference to the operator it names and no other, and
proves a controller's current authority to that operator before each
lifecycle decision. The browser-facing routes require and answer
`Garam-Contract-Version: operation-authority.v1` and the machine
listener's `operation-authority.v2`, and a request naming none or
another is refused naming the one its listener serves (ADR-0079,
ADR-0100, ADR-0118). The specifications are
authoritative for their forms, and
[operators.md](./operators.md) §Delegated operation authority for what
they decide.

**A bot's execution is a versioned contract of its own on the
machine listener** (ADR-0078). Activation, deactivation, introspection
and recovery each require and answer `Garam-Contract-Version:
execution-fence.v2`, and a request naming none or another is refused
naming it, not the operation authority's. A recovery replaces the
bot's credential lineage, so every token minted in the one before is
refused from the next request. A bot's own protected calls carry its
activation's token, under the `executionHeader` scheme each declares.
garam's `api/machine.yaml` is authoritative for both, and
[machine-identity.md](./machine-identity.md) §Generation and lineage
for what they decide. No route adds a 5xx of its own (ADR-0050): an
answer that cannot be decided from current state is the listener's
503.

**Nothing reads, withdraws or revokes what standalone enrollment
left** ([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)). The browser-facing routes that
listed and withdrew a host's approvals and listed and revoked its
supervisors are removed with no alias, and so is the machine API's
token exchange for a supervisor's credential;
[bot-records.md](./bot-records.md) §What the standalone supervisor
left holds what stays.

**`checkBotPermissions`** answers, on `iam:bot.read` on the organization,
what the organization's policy decides for a bot of it taking up to fifty
actions on its PC (`tool-call`, `site-reach`, `secret-use`, each on a
named target): the bot is the principal, each pair is a probe, and the
answer is `allow` or `deny` and never why
([ADR-0248](./adr/0248-the-policy-service-decides-what-a-bot-does-on-its-pc-with-the-bot-as-principal-and-the-thing-it-does-it-on-as-context.md)).

**Managed enrollment is a third versioned contract on the machine
listener** (ADR-0077, ADR-0078). Creating a managed bot requires and
answers `Garam-Contract-Version: managed-enrollment.v2`, and a request
naming none or another is refused naming it. It carries no private
key, and no other route creates a bot. garam's `api/machine.yaml` is
authoritative for the wire, and
[bot-records.md](./bot-records.md) §Separated execution for what they decide.

**Durable submission is a fourth versioned contract on the machine
listener**
([ADR-0083](./adr/0083-a-durable-reply-is-admitted-under-a-fixed-budget-from-its-creation-and-its-key-is-answered-after-it.md)).
`POST /outbox-messages` requires and answers `Garam-Contract-Version:
durable-delivery.v2` and is the message write `POST /messages` makes,
which is unchanged, with the entry's `createdAt` added: a new message
is stored only inside seven days of it on the database's clock, and a
key that already stores one is answered at any time. An adapter
branches on these answers, each carrying the header:

| Status | Kind | When |
|---|---|---|
| 201 | — | the message the key stores, stored now or earlier, or the cross-organization refusal |
| 400 | `invalid_argument` | no or another contract version, naming `durable-delivery.v2`; a malformed body, including a missing `createdAt` or one that is not RFC 3339 |
| 400 | `out_of_range` | `createdAt` later than the decision instant; the entry is kept and a later attempt may be admitted |
| 410 | `deadline_exceeded` | the key stores nothing and the budget has run out; no later attempt changes it |
| 409 | `already_exists` | the key stores a different message |
| 401, 403, 409 `failed_precondition` | as `POST /messages` | the execution fence's refusals (ADR-0080) |
| 404 | — | a garam without the route |

garam's `api/machine.yaml` is authoritative for the wire, and
[messaging.md](./messaging.md) for what the budget decides.

**Policy engine.** Removed. The platform no longer serves a decision
surface; the policy service is a service of its own with its own
contract ([ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)).

**Mail events.** No credential: Amazon SNS signs each message, and
`POST /mail/sns` takes one only where that signature verifies against a
certificate from an SNS host and its topic is one garam was configured
with; anything else is 403 (ADR-0359).

**Probes and metrics.** Nothing, by decision: a probe holds no
credential, so the answer is served where none is needed
([ADR-0021](./adr/0021-liveness-and-readiness.md)). A readiness failure
names the dependency and nothing more, because an error's own text
would otherwise reach a caller that proved nothing.

## What decides the rest

Admission says who is calling. What they may do is decided after it,
and not in the same place on every surface.

- **Browser-facing**: the policy service decides an org-scoped
  request's enforcement, `checkPermissions` and the holders list, one
  question per pair and per candidate over delivered state, and the
  request is answered 503 `unavailable` where it cannot be asked
  ([ADR-0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)).
  The lists and the search filter are the service's too, each object
  of a page one probe in one `Evaluations` call
  ([ADR-0172](./adr/0172-the-lists-and-search-filter-through-the-policy-services-evaluations-as-probes-and-checkpermissions-answers-permit-write.md)),
  and `checkPermissions` answers `iam:permit.write` from it. The
  explanation is the service's too (ADR-0174). The probes are
  each `checkPermissions` pair, each holder candidate, each search
  kind and each object a list filters. How it decides is
  [authz.md](./authz.md).
- **Machine**: by construction more often than by policy. A read is
  scoped by the caller's own identity, so there is nothing to authorize
  past the token there. A state report is decided the same way and by a
  second
  thing besides: the assignment's epoch, which the route refuses a
  stale one of
  ([ADR-0053](./adr/0053-an-agent-and-its-operator-report-state-on-the-machine-listener.md)).
  A sender reading its own message's state is scoped the same way from
  the other side — the caller is the sender the row is matched on, so a
  message it did not send answers as one that is not there
  ([ADR-0055](./adr/0055-a-sender-reads-the-state-of-a-message-it-sent.md)).
  A bot's protected calls are also decided per request by its
  execution fence, and the lifecycle routes
  by the caller's current authority
  (`machine-identity.md` §Generation and lineage).
- **What a machine caller may send** is the exception, and the
  recipient's organization decides which of two things answers it. A
  recipient of the caller's own organization is a policy question the
  policy service answers, except that a recipient naming no bot garam
  holds is admitted unasked and stored as a routing failure
  ([ADR-0024](./adr/0024-policy-decides-what-an-agent-sends.md),
  [ADR-0168](./adr/0168-the-machine-listeners-send-is-the-policy-services-decision-consent-included.md)).
  A recipient across the organization boundary that is not a bot is
  refused unasked, and a bot is asked of the service, whose tenant
  isolation holds the boundary. The refusal returns to the sender as a
  message and tells it nothing of the other organization.
  [authz.md](./authz.md) says how the service decides.
- **Watching a bot is its own grant**, separate from reading one
  ([ADR-0022](./adr/0022-watching-an-agent.md)).
- **Delegated operation authority is decided from current state on both
  listeners**: the policy service is asked the actor, the action and the
  object read current, so an allow recorded earlier is never what a
  later check reads and a decision that cannot be made refuses. A
  controller proof is decided the same way for the hosted operator,
  once the platform has found its grant covers the operation
  ([ADR-0078](./adr/0078-a-lifecycle-authority-activates-a-runtime-generation-and-old-generations-and-lineages-are-fenced.md)).
- **A read describing a write is decided on that write's action.**
  `getOrgDeletionPreview` answers what deleting an organization would
  destroy, a count per resource kind, and is decided on `iam:org.delete`
  rather than `iam:org.read`. It reads and changes nothing, so
  `iam:org.read` would be the shape to reach for; what that would
  publish is the size of an organization to every member who cannot
  delete it. Authorizing the description as the act keeps the two
  answers together: a caller who may not perform the delete is told
  nothing about it. No role gained an action for this, because the owner
  already holds `iam:org.*` ([authz.md](./authz.md) §Statement
  collection).
- **A machine identity's credential events are read on its own
  read.** `listCredentialEvents` answers what garam issued, renewed and
  refused of one operator's or bot's credentials, newest first and
  paged like any list, on `iam:operator.read` on the organization for
  an operator and `iam:bot.read` on the bot for a bot; any other
  subject, a supervisor's GRN among them, is refused with 400
  ([garam ADR-0345](https://github.com/garamsh/garam/blob/a7fc959542f7a9155a47bf08e83b19160c139598/docs/architecture/adr/0345-the-bots-a-supervisor-held-and-a-supervisors-credential-events-are-deleted-and-the-credential-kinds-name-no-supervisor.md),
  [ADR-0114](./adr/0114-every-machine-credential-issuance-renewal-and-refusal-is-an-audit-event-read-on-the-subjects-own-read.md)).
  No event carries a key, token, credential or certificate
  ([machine-identity.md](./machine-identity.md) §Credential events).
- **An organization's send and change events are read on
  `iam:audit.read`.** `listSendEvents` (`GET /v1/orgs/{org}/send-events`)
  answers the sends naming the organization as sender or recipient and
  `listChangeEvents` (`GET /v1/orgs/{org}/change-events`) its creation and
  each member added, removed or given another role, newest first and
  paged like any list; the policy service
  decides the action
  ([ADR-0201](./adr/0201-garam-records-a-membership-change-in-the-change-itself-and-reads-send-and-change-events-through-two-routes-on-iam-audit-read.md),
  [audit.md](./audit.md)).
- **An organization's policy writes and denials are read on
  `iam:audit.read`.** `listAuditRecords`
  (`GET /v1/orgs/{org}/audit-records`, with `pageSize` and `pageToken`)
  relays the policy service's `ListAuditRecords` as the signed-in
  user, newest first and paged
  ([ADR-0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md),
  [ADR-0148](./adr/0148-the-policy-service-records-every-policy-write-and-every-denial-for-the-organization-it-concerns.md)).
  The service decides the read and its refusal is the answer: 403 for
  a reader it refuses, 400 for a token it never issued, 503 when it
  cannot be reached and 504 when the call times out. The platform
  stores and filters nothing
  ([audit.md](./audit.md) §The policy service's record). The CLI
  derives `garam audit-records list` from it.
- **An organization's events, its mail to every member and its bots'
  access log are the platform's own.** `listOrgEvents`
  (`GET /v1/orgs/{org}/events`, `iam:event.read`) answers what happened beyond
  the audit, newest first and paged like any list; `sendOrgMail` (`POST /v1/orgs/{org}/mail`, `iam:mail.send`) keeps
  one mail for each member and answers how many it reached;
  `listMyOrgMail` (`GET /v1/me/org-mail`) reads one's own, and what
  Cowork tells one is `listMyCoworkNotices`'s
  ([ADR-0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md));
  `listOrgRegisteredBotAccess` (`GET /v1/orgs/{org}/registered-bot-access`,
  `iam:bot.register`) answers every registered bot's access log in one
  call ([ADR-0282](./adr/0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md)).
  Decided, not built: `listMyInbox` answers both and the person's tasks
  in one shape, and the task and notice operations of Cowork answer 410
  `app.update_needed` once an organization's tasks are moved
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
  decision 21).
- **The public skills and a current skill are a person's alone.**
  `listPublicSkills` asks no action, `addPublicSkill` and
  `getCurrentOrgSkill` ask theirs on the organization and its pages, and
  a bot and a delegated token are refused all three
  ([organizations.md](./organizations.md) §Organization skills). Decided,
  not built: a bot with the right is taken for them (ADR-0473).
- **A Cowork write answers a token that may not read only what it
  sent.** A bot's token without `iam:document.read` is answered those
  values, the ID and the version
  ([ADR-0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md)
  decision 12).
- **An organization's role links, guardrails and permits are relayed
  to the policy service.** `/v1/orgs/{org}/iam-policies` serves
  `createIamPolicy`, `listIamPolicies`, `getIamPolicy`,
  `deleteIamPolicy`, `createIamPolicyVersion`, `activateIamPolicy`,
  `rollbackIamPolicy`, `renameIamPolicy`, `deactivateIamPolicy`,
  `checkIamPolicy`, `tryIamPolicy` and `testPermissions`, the kind
  (`role-link`, `guardrail`, `permit`) in the body. The platform names
  the signed-in user as the writer and stores none of the body, so the
  service's answer is the response: 403 for a writer it refuses (only an
  owner writes a permit), 400 for an invalid body, 404 and 409 as it
  made them, 503 when it cannot be reached, 504 when the call times out,
  and a write refused stores nothing. The platform answers 400 itself
  for a role link it derives from a membership. It answers 409 itself
  for a change by hand to a policy the platform wrote, and 400 for a
  name a policy may not take. `listIamPolicies` is the service's read,
  not filtered here, asked with each policy's body; `updatedBy` is empty
  where the service wrote with no writer. `listAuditRecords` takes a
  `policy` to keep to one policy's records, and `listOrgs` answers the
  caller's `role` in each organization. The `/v1/orgs/{org}/policies*`
  operations are removed
  ([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)),
  and the store and tables behind them wait for round 14 of #1796
  ([ADR-0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md),
  [authz.md](./authz.md) §Managing policies over HTTP).
- **Every list pages one way.** A paged list takes `pageSize` (absent
  or 0 is the list's bound, 100 unless the list names its own; negative
  is a 400) and `pageToken`, the `nextPageToken` the previous page
  answered. A token is opaque and names the last entry of its page by
  the value the list is ordered by and its id, so entries that share
  that value are neither skipped nor repeated, and a token no page
  answered is a 400 `invalid_argument`. A page without `nextPageToken`
  is the last. Each list keeps its order, chat and the event lists
  newest first
  ([ADR-0329](./adr/0329-every-list-of-the-browser-api-pages-by-pagesize-and-an-opaque-pagetoken-naming-its-last-entrys-sort-value-and-id.md)).
- **A list answers only the objects its caller may read.**
  `listGroups`, `listProjects` and `listBots` are
  authorized on their read action on the organization, and then drop
  each object whose own read the caller is denied: the read
  `getGroup`, `getProject` and `getBot` each
  make on the object. A Deny on one object therefore hides it from the
  list as it refuses its read. Every object of a page is asked in one
  `Evaluations` call to the policy service, as a probe, and an error of
  the service is a 503 `unavailable`, never an empty page; a policy is
  asked on its organization, so it is hidden only with the whole list
  ([ADR-0172](./adr/0172-the-lists-and-search-filter-through-the-policy-services-evaluations-as-probes-and-checkpermissions-answers-permit-write.md),
  [authz.md](./authz.md)). **A short page does not mean the end.** The
  page is filtered as read, so `pageSize` counts the stored rows and
  `nextPageToken` names the last row read, and a page can hold fewer
  objects than its size, or none, with more after it; a client pages
  until a page comes back without `nextPageToken`. Lists gated
  on a parent object — a group's or project's members, an operator's
  keys — are not filtered: the
  parent's read is what decides them.
- **A Cowork page's conversations are paged, its comments are not.**
  The comment lists page through `threads`, the last said in first, and
  carry the latest 200 `comments` on the first page alone. `threads` is
  always there, `[]` where nobody said anything
  ([ADR-0383](./adr/0383-a-conversation-is-held-to-the-first-and-last-character-of-its-words-its-place-is-sealed-in-its-first-comments-row-and-a-comment-asks-who-reads-before-it-is-written.md)).
- **A caller's own teams are one filtered list.** `listGroups` with
  `member=me` answers only the groups the signed-in caller belongs to,
  ordered, paged and filtered as the unfiltered list is, and authorized
  on the same `iam:group.read` on the organization. The filter names the
  caller and nobody else, because who else belongs to a group is
  `listGroupMembers`', which is decided per group.
- **A name search answers each kind as its list would.** `searchOrg`
  takes `q`, 1 to 100 characters once trimmed, and finds the
  organization's people, bots, teams, policies and projects whose
  name or identifier holds it, case aside. It is the console palette's
  read (ADR-0113). `%` and `_` in `q` match only themselves. Each kind
  is authorized on its list's own check on the organization, and a
  kind the caller fails is left out of the answer. Bots, teams,
  policies and projects then drop each object whose own read is
  denied, in one `Evaluations` call per kind, as the filtered lists
  above do (ADR-0172). A person is found by nickname or identifier, and
  a bot
  by its name or identifier, answered with its name where it has one
  ([ADR-0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)). Each kind answers its
  first `limit` objects (1 to 20, 5 by default) in its list's order,
  and counts the readable matches past them. The match runs in each
  store, so a search reads the rows that match and not the whole list.
  People are the exception: the organization's memberships are read
  whole, and the user store matches among them, since memberships and
  nicknames are two domains'. Policies are the other: the policy
  service stores them and has no search, so the platform reads the
  organization's list through the relay and matches each name or
  identifier itself, in identifier order.
- **A member may ask what it may do, and the answer decides nothing.**
  `checkPermissions` takes up to 50 pairs of an action and a resource
  of the caller's organization, the resource named by its kind and the
  identifier segment its own path takes. Every write is still decided
  when it arrives, so an answer is a hint the console renders by and
  not a grant
  ([ADR-0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md) §Role-aware UI).
  Each pair is answered allow, deny or unknown:
  - **allow or deny**, where enforcement is the policy service's
    decision alone, put as enforcement puts it. No answer says why. A
    missing group or project answers as a denied one, so the answer
    tells no one what exists.
  - **deny or unknown** for an action a mint decides together with a
    delegation grant: `iam:bot.create`, `iam:bot.configure` of one bot,
    `iam:bot.recover`, `iam:bot.replace`,
    `iam:bot-template.publish`,
    `iam:execution-profile.read` and `iam:bot.execution-read`
    ([ADR-0078](./adr/0078-a-lifecycle-authority-activates-a-runtime-generation-and-old-generations-and-lineages-are-fenced.md)).
    The pair is put to the check the mint runs, through the one
    function both call
    (`platform/internal/operator/authority_service.go`,
    `AuthorizeOperation`). A deny there is the mint's refusal, so it is
    answered deny. An allow leaves the grant, which `checkPermissions`
    does not read, so it is answered unknown.
  - **allow or deny** for `iam:operator.delegate`. It is put to the
    check every write of a delegation and of a control endpoint runs,
    through the one function they all call
    (`platform/internal/operator/authority_service.go`,
    `AuthorizeDelegation`), and that check is all of their authority.

  - **allow or deny** for `iam:bot.configure` on the organization,
    which the operations on the organization, applying a skill to it
    among them, enforce by `Check` alone.

  So `unknown` is answered exactly where a delegation grant is left to
  decide, and nowhere else. The pairs `Check` alone decides are put to
  the service in one `Evaluations` request
  ([ADR-0463](./adr/0463-a-parsed-policy-is-kept-past-its-request-and-a-permission-check-asks-in-one-batch.md)).
  - **deny** for an action garam does not define, because a role's
    wildcard such as `iam:org.*` would otherwise allow a name no
    operation checks.

  A defined action paired with a resource kind none of its operations
  address is refused with 400 naming the pair, and one pair the policy
  service cannot decide fails the whole request rather than answering
  the rest.
- **A member may ask why, from the inputs enforcement uses.**
  `explainPermission` takes one pair, named as `checkPermissions`
  names one, and answers the decision `checkPermissions` answers it,
  asked of the policy service's `Evaluate` as a probe
  ([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)).
  Its grounds are the service's reasons: a role link, named by its
  reserved identifier and the path it reaches the caller by (the
  organization, a team or a project); a guardrail or a permit, named
  by GRN; a system policy, named by its file name; or an error of
  evaluation. An allow names each policy that permits, a deny each
  that forbids, and a deny that nothing forbids names none.
  - **A policy the caller cannot read is named without content.** A
    guardrail or a permit carries its name and text only where the
    caller holds `iam:policy.read` on the organization; otherwise it
    is named by its identifier alone.
  - **An action decided past the check is explained no further than
    its decision**: the mint-decided actions and
    `iam:operator.delegate` answer `checkPermissions`' decision with no
    grounds, since their operation is what decides. An action garam
    does not define is answered deny as such.
- **Who holds an action is a list read on `iam:org.member-list`.**
  `listPermissionHolders` puts one pair to the policy service for each
  member and bot of the organization, each asked as enforcement asks
  it: a member with its role-derived statements and groups, a bot,
  which holds no role, with its groups alone. It is authorized on
  `iam:org.member-list`, the action `listOrgMembers` is, because the
  answer names members; bots are asked only where the caller also
  holds `iam:bot.read`. A page asks at most fifty candidates —
  members, then bots, each in GRN order — and answers those the
  service allows with the token of the next page, so one request costs
  the service what one `checkPermissions` request does. Its bound is
  therefore its own and not the one other lists share: 50. An action decided
  past the service is refused with 400, since the service is not what
  decides who holds it.

One of ADR-0036's decisions is a commitment rather than a rule deciding
anything today: **no surface serves a secret's value**, garam's
listeners included. garam has no secret to serve — `secret` is a domain
it does not have yet ([domains.md](./domains.md) §Future domains) — so
what the commitment binds is the surface that serves that domain when it
arrives
([ADR-0036](./adr/0036-a-secret-in-garam-is-a-reference-not-a-value.md)).

## The registry

**Built (#1788).**
[ADR-0143](./adr/0143-a-service-is-declared-by-one-manifest-that-is-its-cedar-schema-and-garam-serves-what-the-manifests-say.md)
item 6 adds two read-only operations to the browser-facing listener,
both answered from `lib/grn`'s generated catalogue and neither reading
an entity.

- **`getRegistry`** (`GET /v1/registry`) lists each service with its types
  and its actions. An action declared before any operation asks it is
  left out: a rule editor offers what it reads here, and a rule naming
  such an action would block nothing.
- **`describeGrn`** (`GET /v1/registry/grn?grn=<name>`) answers a name's
  service, type, entity type, parent, locator and the actions that
  apply to its type. The name is a query parameter, never a path
  segment. A name of a service or type no manifest declares is answered
  `known: false` with status 200; a string that is no GRN is refused
  with 400.
- **What admits a caller** is a session, and nothing decides the rest:
  neither operation asks the policy service.

## A bot on the browser-facing listener

**Unbuilt.**
[ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
admits a bot to the browser-facing listener as itself. Until it is
built, that listener admits a session alone (§What admits a caller),
and garam's `api/openapi.yaml` declares no scheme for anything else.

- **What admits it** is a bot access token whose audience is the browser
  API, presented as `Authorization: Bearer` and read on every request
  beside the bot's assignment and lineage
  ([machine-identity.md](./machine-identity.md) §Browser tokens).
- **What decides the rest** is the policy service, on the bot's GRN
  and its groups with no role statements ([authz.md](./authz.md) §A
  bot on the browser-facing listener).
- **What it never reaches**, whatever a policy grants: any operation
  outside `/v1/orgs/{org}` for the organization its GRN names — sign-in,
  sessions, the device grant, `/v1/me`, the organization list and
  creation, and invitations by token — and `issueOperatorKey`,
  `createInvitation` and `mintOperationAuthority` inside it.
- **What records it.** The request line names the bot's GRN in the
  machine principal's field, not the user's.

## The issuer's endpoints

**Built (#1757).**
[ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
adds four endpoints, served only when a signing key is configured.
With none, none is registered and nothing else changes.

- **The issuer is one identity**, `GARAM_IDENTITY_ISSUER`, the API's
  origin with its `/api` prefix, so the console's rewrite forwards all
  three public paths and no new host exists.
- **Discovery and the JWKS** are
  `<issuer>/.well-known/openid-configuration` and
  `<issuer>/oauth/jwks`, on the browser-facing listener and answered
  without a credential.
- **The token endpoint** is `<issuer>/oauth/token`, on the
  browser-facing listener. The subject token is the whole credential
  ([machine-identity.md](./machine-identity.md) §The issuer), until a
  desktop adds an `actor_token`, a bot assertion its session's key
  signed, and is answered a bot's delegated token
  ([ADR-0372](./adr/0372-a-desktop-exchanges-its-key-bound-session-for-a-bots-token-by-a-bot-assertion-its-session-key-signed-and-garam-answers-the-records-owner-as-sub.md)).
- **Introspection** is `/oauth/introspect` on the machine listener,
  admitting an installation (`grn:<org>/iam/installation/<slug>`) by its
  `private_key_jwt` assertion, where its app's record says so, and
  answering for tokens of that app's audience alone. A bot's token,
  which is bound to a key, is active only where the call names
  `dpop_jkt`, the thumbprint of the proof's key the installation
  verified, and it is that key, and the answer then names `act`,
  `client_id` and `scope` ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)).
- **A bot's delegated token is taken by garam's own routes** under
  `DPoP` beside a proof of its key, with the issuer's identifier as
  `aud`, wherever a route reads the bot's credential: the machine
  listener's bot mailbox, message post and connection token, and the
  browser-facing routes a registered bot calls; the connection
  token's answer names `kind` and `user_agent_comment`
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)).
- **A bot on a cluster asks with a card** on the browser-facing
  listener, `askInBotChat`, by its delegated token with
  `iam:message.send` alone; the person reads and answers cards by their
  session ([messaging.md](./messaging.md) §A bot's cards).
- **An installation's token** is asked of the machine listener's
  `/oauth/token` with its GRN as `client_id` and `audience` `policy`,
  and answered the issuer's JWT for the policy service
  ([machine-identity.md](./machine-identity.md)).

**Built, decided by
[ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md):
apps are the callers named here.** The cluster-connection surface's
caller is an instance of the `garam-bot-connector` app, registering with
no token and then presenting an instance's token, and the
browser-facing surface serves `/v1/orgs/{org}/apps`,
`/v1/orgs/{org}/installations` and
`/v1/orgs/{org}/installations/{installation}/instances` in place of the
cluster routes ([apps.md](./apps.md)).

## What a specification is authoritative for

One specification per listener, and a third listener repeats that
rather than reopening it (ADR-0019), with one exception.
garam's `api/openapi.yaml` is the source of truth for what `garam
serve api` serves (ADR-0004), and garam's `api/machine.yaml` for what
`garam serve machine` serves (ADR-0019). The exception is the paths
under `/cluster-connection/v1alpha1/`, which the same listener serves
from `bot/api/cluster-connection/v1alpha1/openapi.yaml`, read in
place by `make -C platform gen`; no copy is kept. Its refusals carry the
interface's `{error, message}` body (T-5), not the listener's.

Each is also written for the caller its listener admits, and the two
are not held to agree: a value both files carry is described in each
for what that file's caller does with it, and each file defines every
member a caller of its own listener can meet
([ADR-0059](./adr/0059-the-two-specifications-prose-is-not-held-to-agree-and-each-defines-every-member-its-own-caller-meets.md)).
That prose lives in the two files rather than here: each
`info.description` names the caller its file is written for, and each
enum's `description` is authoritative for what its members mean to that
caller. Nothing compares one file with the other (§What nothing checks).

That authority is enforced rather than asserted. `make gen` writes
`platform/api/server.gen.go` and `platform/api/machine/server.gen.go`
from the two specifications, `platform/internal/api` and
`platform/internal/machineapi` implement what is generated, and
`make check-gen` — which `make ci` runs — fails when the committed
output and the specifications disagree. A path, a parameter or a model
therefore cannot diverge from the file describing it.

An operation a specification states and this server does not build yet
is named under `exclude-operation-ids` in the listener's generator
configuration (`platform/api/oapi-codegen.yaml`,
`platform/api/machine-codegen.yaml`). No route is generated for it, so
it answers as a path the listener does not serve: 404 with no problem
body, which a client reads as "this server has no such operation"
rather than "no such thing".

It is authority over the shape of what the listener serves, and not
over the whole of what a caller can meet. Each specification states two
limits on itself, in the file rather than here, because the reader they
address holds the specification and nothing under `docs/`:

- **A declared response set is not the complete set of statuses an
  operation can answer**, because a 5xx belongs to the listener rather
  than to a route
  ([ADR-0050](./adr/0050-a-specification-states-its-listeners-5xx-once-and-declares-none-per-operation.md)).
- **The `version` field promises nothing across versions**
  ([ADR-0049](./adr/0049-neither-published-specification-promises-anything-across-versions.md)),
  and the image tag of ADR-0039 names a build rather than either
  document. For garam's `api/openapi.yaml` the contract's version is
  its paths' `/v1` instead (§Stability and deprecation). That stays true until a release carries a tested window
  for the contract a file defines: ADR-0079 accepts adjacent-release
  compatibility for the interservice contracts, unbuilt, and the pull
  request building that test changes the file's sentence.

What each limit covers is in the two files, named here and not copied.

A caller meets one more limit, which neither file states. **Both
listeners bound a request body at 1 MiB before anything decodes it**,
the figure the composition root holds as `maxRequestBody` in
`platform/internal/cli/cli.go`. Two bodies have a bound of their own: an
instance's report on the machine listener, 4 MiB, and a file of the
Cowork or of an order on the browser listener, 8 MiB. The browser
listener answers a body past its bound with 413 and its `Error`, kind
`invalid_argument`, from the one decoder every browser handler of JSON
reads a body through. The Cowork's two file handlers say the same, and
an order's two answer 413 with the reason `order.file_size`. The machine
listener refuses it as an invalid argument with 400, because each of its
handlers decodes on its own. The bound is on the request rather than a
field, which is what leaves it standing where §What nothing checks says
a declared constraint does not.

**A refusal names its rule where the kind cannot.** The browser
listener's `Error` carries an optional `reason`, a stable code, where
one status and kind cover refusals a client must tell apart (#1380): an
invitation used against one that lapsed, and each rule a policy document
breaks, with `path`, a JSON Pointer into the document. The codes are
listed in garam's `api/openapi.yaml` `Error.reason`; a client branches
on them and never on `detail`, and one that does not know a code reads
the kind as before. A reason the policy relay's gRPC client reads from
the service's `ErrorInfo` status detail
(`platform/internal/wire/error.go`) is the code the API answers
unchanged.

**A provider sign-in can land on a path of one of garam's apps.**
`POST /v1/auth/login/{provider}` starts the same flow as `GET` and takes
`app` and `next` in its form body (ADR-0135). `app` names the console,
which is also the choice where it is absent, and any other value is
refused
([ADR-0245](./adr/0245-cowork-is-removed-and-documents-chat-and-mail-take-its-role.md)).
A path off that app is dropped by the rule the site applies to the
password sign-in (`platform/internal/api/return_path.go`,
`lib/platform-sdk-ts/src/return-path.ts`), which bounds it in UTF-8
bytes and is tested on both sides against one table, garam's
`api/return-path-vectors.json`, which the platform reads at the pinned
garam version. What is kept
is held on the login's `oauth_states` row: the console path, whether
the person confirmed their age (`ageConfirmed`), and the sign-in a login
that adds a way was started on (`add`, garam ADR-0462). It is spent
with the state by the callback that completes and expires with it. The
callback redirects to it, checked again, or to `/console`, and no answer
repeats it. A cross-site form can start such a login, and the most it
decides is where inside one of garam's apps that login lands.

The other surfaces are fixed differently. The earlier engine's wire
contract, `platform/proto/garam/authz/v1`, is removed with it. The
probes have no specification at all: their paths, and the
ports they answer on, are interface rather than implementation, so
changing one supersedes the ADR that set it instead of editing a handler
(ADR-0021, [ADR-0023](./adr/0023-web-probes.md)). The metrics surface is
fixed by nothing at all; [ADR-0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)
decides which port answers it.

## What nothing checks

**Generation copies prose and reads none of it.** Which prose it copies
differs by kind, measured on 2026-09-03 by perturbing one description
of each kind in each specification and running `make gen` and
`make -C platform-web gen`: a schema's `description` reaches
`platform/api/server.gen.go`, `platform/api/machine/server.gen.go` and
`platform-web/src/types/api.ts`, an operation's reaches
`platform-web/src/types/api.ts` alone, and a tag's reaches none of the
three. So `make check-gen` and `make -C platform-web check-gen` fail on
a schema description edited without regenerating, and pass on any text
at all: each compares one specification against its own output, never
one against the other, and never prose against what the code does. A
decision that changes what an operation does leaves the text stating the
old behaviour with every check green.

That is not hypothetical. ADR-0035 changed what garam does with a
message it may not route. [domains.md](./domains.md) moved with it and
garam's `api/machine.yaml` did not, in two places: `postMessage`'s
description stated the new behaviour as explicitly not what happens,
corrected in
#530, and the `message` tag's description, corrected in #532. Neither
is a schema description and no TypeScript output is generated from that
file, so on the reach stated above neither moved a generated byte. Both
were found by someone running the service rather than by anything in
the repository.

**Nor does it cover which statuses an operation declares.** A response
is not part of what oapi-codegen writes: adding a `'500'` to one
operation and running `make gen` leaves `platform/api/server.gen.go`
byte-identical, so `make check-gen` reads a response set in neither
direction — a status declared that cannot occur, and one that occurs
undeclared, are both invisible to it. #698 is the same fact in the
history: it changed four operations' response sets and moved no
generated Go file. What does move is `platform-web/src/types/api.ts`,
generated from garam's `api/openapi.yaml` and held against it by
`make -C platform-web check-gen`, so the browser client's types follow a
response set while the server's do not — and garam's `api/machine.yaml`
has no consumer of that kind at all. What `make gen` writes from it is
the generated Go §What a specification is authoritative for names, which
a response set leaves as untouched as it leaves
`platform/api/server.gen.go`.

**An operation the description holds and garam does not build yet is
left out of the generated server.** Garam's description is one file for
every change that builds it, so the commit `platform/go.mod` pins can
hold operations of a change that has not landed.
`platform/api/oapi-codegen.yaml` lists those by operation, and the
change that builds one takes it off. An operation on the list has no
route. A part of a request to an operation garam does serve, that garam
does not build, is refused with 501 where passing over it would do
something else than was asked.

**Nor does it cover the two specifications against each other.**
`BotProvisioningState` and `ProvisioningState` describe one stored
value under two names, as `BotRuntimeState` and `RuntimeState` do. No
target pairs them, and ADR-0059 decides they are not held to agree in
any case. What is held is that each file defines every member a caller
of its own listener can meet, which is not a string relation between
two files: a reviewer is what checks it.

**Nor does it cover a constraint that is not a type.** The two
specifications carry 25 of them — `minimum`, `maximum`, `minLength`
and `maxLength` — and none reaches a running process: oapi-codegen
writes the field and no check, and neither listener installs a
request-validation middleware. What does bind is the type the field is
generated as, because the body is decoded into it exactly once and a
value that does not fit is refused there. So a bound a caller must not
cross is declared as the field's `format` where the bound is a width,
and otherwise held by the code that owns the rule.
`PolicyRollback.version` is both: `format: int32` is the width the
policy service stores a version at, and `minimum: 1` is its own rule,
which it refuses a version below (#865).

## Stability and deprecation

The browser listener's contract is versioned by its paths
([ADR-0327](./adr/0327-the-browser-api-is-served-under-v1-answers-a-refusal-as-an-rfc-9457-problem-and-keeps-a-deprecated-path-answering-ninety-days.md)):

- **Every path of garam's `api/openapi.yaml` is under `/v1`**, except
  the issuer's `/.well-known/openid-configuration`, `/oauth/jwks` and
  `/oauth/token` (§The issuer's endpoints). The probes and `/metrics`
  carry no prefix, and neither does anything on the machine listener.
  A change that breaks a caller of a `/v1` path is not made under
  `/v1`. A provider's redirect URL ends in
  `/v1/auth/callback/{provider}`, and a browser reaches the listener
  at `/api/v1/…` through the web apps' rewrite, which passes the path
  on unchanged.
- **A path is deprecated before it is removed, and answers at least
  ninety days after.** From the change that marks its operation
  `deprecated: true`, every answer carries `Deprecation: @<unix
  seconds>` (RFC 9745) and `Sunset: <HTTP-date>` (RFC 8594). The table
  of deprecated routes is `deprecatedRoutes` in
  `platform/internal/api/deprecation.go`, keyed by the route pattern
  the router matched and applied by the `Deprecations` middleware
  `serve api` wraps every route in; a test holds each entry to the
  ninety days. It is empty: nothing under `/v1` is deprecated.
- **A refusal is an RFC 9457 problem**, `application/problem+json`:
  `type` `about:blank`, `title` the reason phrase, `status`, `detail`
  for a person and `instance` the request's path, with `kind`,
  `reason`, `path` and `resource` as extension members. The one writer
  is `writeError` in `platform/internal/api/error.go`; the schema is
  `Error` in the specification, which states the members' meaning.

## Where a change to a surface lands

A decision that changes what admits a caller, what a caller may reach,
or what an operation answers is not landed when the handlers are. It
has four places to reach, guarded by different things:

- **The ADR** that records it.
- **This document**, where the surfaces and what admits a caller are
  the present state. "Decisions land in pairs" in
  [README.md](./README.md) pairs an ADR
  with the responsibility documents it affects, and this is the one the
  API has.
- **The specification for the listener it changed** — schema and prose
  both. The schema is guarded by `make check-gen`; the prose is guarded
  by nobody, which is the whole of §What nothing checks.
- **The responsibility document for the domain whose behaviour
  changed**, under the same rule.

The third is the one that has been missed twice. Reaching it depends on
an author having read this far, which is weaker than a check;
§Not decided says what closing that would take.

## Not decided

- **Whether "Decisions land in pairs" reaches a specification.** It
  names the
  responsibility documents and [README.md](./README.md) itself. This
  one is inside its reach; garam's `api/openapi.yaml` and
  `api/machine.yaml` are neither and are not. Listing the API
  as a concern closes the half a document can close — an ADR that
  changes an endpoint now has a responsibility document to be paired
  with — and leaves the half only a rule can. What that rule should say
  is the index's to decide and not this document's.
- **What the metrics surface carries.** `/metrics` is served by `garam
  serve api` and `garam serve machine` on a port of their own (§The
  surfaces, [ADR-0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)), and no ADR decides what either exposes beyond the
  count `garam serve machine` keeps of its requests by how each
  authenticated, `garam_machine_requests_total`
  (`platform/internal/cli/machine_token.go`), which ADR-0100's migration
  plan gated removing the certificate path on.
- **Whether anything outside the cluster reaches any listener.** The
  chart renders four `ClusterIP` Services and refuses to offer a value
  that would expose one (ADR-0042), so exposure is the deployment's
  decision. What may stand in front of each listener differs between
  them, and `deploy/charts/garam/README.md` is where that is stated.

## Decisions this rests on

The decisions the state above is made of. An ADR that changes what a
caller reaches, what admits it, or what a listener answers belongs on
this list, which is the quickest test of whether a change is one this
document owes an update.

- [ADR-0002](./adr/0002-iam-style-policy-model.md) — policies decide
  every org-scoped request
- [ADR-0003](./adr/0003-single-cli-topology.md) — one binary; the
  earlier engine's process is removed (ADR-0177)
- [ADR-0004](./adr/0004-openapi-first-api.md) —
  garam's `api/openapi.yaml` is the source of truth for what
  `serve api` serves
- [ADR-0005](./adr/0005-server-side-sessions.md) — a session is a row,
  and the cookie carries the token naming it
- [ADR-0009](./adr/0009-web-frontend.md) — the browser reaches the API
  through a same-origin `/api/*` rewrite, so the cookie needs no CORS
  layer
- [ADR-0012](./adr/0012-agent-operator-model.md) — garam never dials a
  bot
- [ADR-0013](./adr/0013-agent-messaging.md) — garam is a message API an
  adapter polls
- [ADR-0015](./adr/0015-operator-identity.md) — an operator
  authenticates as a bot does, on the same listener
- [ADR-0017](./adr/0017-machine-process.md) — that listener is a
  process of its own, taking neither the browser API's proxy nor its
  cookie
- [ADR-0019](./adr/0019-machine-openapi-spec.md) — one specification
  per listener, and garam's `api/machine.yaml` is the machine
  listener's
- [ADR-0021](./adr/0021-liveness-and-readiness.md) — the two probes
  answer where a caller needs no credential, and their paths are
  interface
- [ADR-0022](./adr/0022-watching-an-agent.md) — watching is a grant of
  its own
- [ADR-0023](./adr/0023-web-probes.md) — the web app answers the same
  two probes
- [ADR-0024](./adr/0024-policy-decides-what-an-agent-sends.md) — a
  policy decides what a bot may send
- [ADR-0027](./adr/0027-a-watch-crosses-processes-through-postgres.md)
  — the two listeners cross through Postgres and never call each other
- [ADR-0028](./adr/0028-oauth-state-is-a-server-side-record.md) — a
  login's state is a record the callback spends
- [ADR-0030](./adr/0030-the-login-write-rate-is-bounded-at-the-store.md)
  — the login write rate is bounded at the store
- [ADR-0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)
  — a sign-in start is bounded by client, and metrics and `serve api`'s
  probes answer on a port of their own
- [ADR-0035](./adr/0035-a-cross-organization-message-needs-both-organizations-consent.md)
  — a cross-organization message needs both organizations' consent
- [ADR-0036](./adr/0036-a-secret-in-garam-is-a-reference-not-a-value.md)
  — no surface serves a secret's value
- [ADR-0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md)
  — `listAuditRecords` relays the policy service's audit record as the
  signed-in user, the service deciding the read on `iam:audit.read`
- [ADR-0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)
  — the browser listener's enforcement asks the policy service, and a
  failure of it is a 503
- [ADR-0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)
  — a pending invitation is listed by an id that admits no one, and
  revoking deletes it
- [ADR-0040](./adr/0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)
  — the machine listener presents a pinned garam server certificate,
  read per handshake
- [ADR-0041](./adr/0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
  — a password is garam's own credential, served as an endpoint rather
  than a provider
- [ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)
  — the chart is authoritative for the addresses and for what may stand
  in front of them
- [ADR-0044](./adr/0044-the-development-only-sign-in-provider-is-removed.md)
  — the development-only sign-in provider is removed
- [ADR-0049](./adr/0049-neither-published-specification-promises-anything-across-versions.md)
  — neither specification promises anything across versions, and each
  says so in its own text
- [ADR-0050](./adr/0050-a-specification-states-its-listeners-5xx-once-and-declares-none-per-operation.md)
  — a specification states its listener's 5xx once and declares none
  per operation
- [ADR-0327](./adr/0327-the-browser-api-is-served-under-v1-answers-a-refusal-as-an-rfc-9457-problem-and-keeps-a-deprecated-path-answering-ninety-days.md)
  — the browser API is served under `/v1`, answers a refusal as an
  RFC 9457 problem, and keeps a deprecated path answering ninety days;
  supersedes ADR-0049 for garam's `api/openapi.yaml`
- [ADR-0329](./adr/0329-every-list-of-the-browser-api-pages-by-pagesize-and-an-opaque-pagetoken-naming-its-last-entrys-sort-value-and-id.md)
  — every paged list takes `pageSize` and an opaque `pageToken` naming
  its last entry's sort value and id, and answers `nextPageToken`
- [ADR-0053](./adr/0053-an-agent-and-its-operator-report-state-on-the-machine-listener.md)
  — an operator and a bot each report state on the machine listener,
  on a route of its own, fenced by the assignment's epoch
- [ADR-0055](./adr/0055-a-sender-reads-the-state-of-a-message-it-sent.md)
  — a sender reads the state of a message it sent, and garam announces
  nothing
- [ADR-0059](./adr/0059-the-two-specifications-prose-is-not-held-to-agree-and-each-defines-every-member-its-own-caller-meets.md)
  — the two specifications' prose is written for different callers and
  is not held to agree, and each defines every member its own caller
  meets
- [ADR-0078](./adr/0078-a-lifecycle-authority-activates-a-runtime-generation-and-old-generations-and-lineages-are-fenced.md)
  — a lifecycle authority activates a bot's generation, and its
  older generations and replaced lineages are refused per request, on
  the machine listener under a contract version of its own
- [ADR-0079](./adr/0079-interservice-contracts-keep-adjacent-releases-compatible-and-replay-by-stable-identifier.md)
  — interservice contracts keep adjacent releases compatible in both
  upgrade orders, unbuilt
- [ADR-0083](./adr/0083-a-durable-reply-is-admitted-under-a-fixed-budget-from-its-creation-and-its-key-is-answered-after-it.md)
  — a durable reply is admitted on a versioned route of its own under
  a fixed seven-day budget from its creation, and its key is answered
  after it
- [ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)
  — every machine caller authenticates with a garam-issued credential
  and short-lived tokens over server TLS
- [ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)
  — garam signs every message the machine listener hands out, and that
  listener publishes the keys it signs with on an operation a caller
  with no credential reaches
- [ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)
  — garam keeps no legacy path no live deployment uses: an operator
  enters by a key alone
- [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)
  — every legacy path goes now with nothing migrated: the browser
  surface serves no definition and names no bot, and the machine
  listener authenticates no certificate
- [ADR-0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)
  — a managed bot carries a name on its own record, set at creation
  on both machine routes and renamed on the browser surface under
  `iam:bot.rename`, authorized on the bot itself
- [ADR-0120](./adr/0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)
  — the CLI signs in by the device grant, and the browser API accepts
  its session as a bearer wherever it accepts the cookie
- [ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
  — a bot calls the browser API with a bot access token of the browser
  audience, authorized by the policies reaching its GRN, inside a
  floor no policy lifts; unbuilt
- [ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
  — the issuer's discovery, JWKS, token and introspection endpoints,
  served only with a signing key; built for a CLI session's exchange
  (#1757)
- [ADR-0186](./adr/0186-the-cluster-connection-routes-are-served-from-the-interfaces-own-specification-vendored-at-a-pinned-commit.md)
  — the paths under `/cluster-connection/v1alpha1/` are served from
  garam-bot-operator's specification, vendored at a pinned commit
- [ADR-0383](./adr/0383-a-conversation-is-held-to-the-first-and-last-character-of-its-words-its-place-is-sealed-in-its-first-comments-row-and-a-comment-asks-who-reads-before-it-is-written.md)
  — a comment on a Cowork page asks the policy service who reads the
  page before it is written
- [ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
  — built: `listAccessLog`; not built: the managing routes take a bot's
  delegated token, but for those that are a person's; `undoOrgChange`; and
  `listKeptSecrets`, `takeKeptSecret`, `answerPermissionRequest` and
  `resumeBotChanges`, which take a person's session; and
  `askForPermission`, which takes a bot's token
