# Machine Identity

Who is calling on the listener a machine identity authenticates on
(ADR-0100), what a bot presents to the browser-facing listener
(ADR-0123), how a first-party service acts in an organization
(ADR-0129), the evidence of how each caller authenticated
(ADR-0109), and how the programs inside our servers authenticate each
other (ADR-0337). Implemented by `platform/internal/machine`.

Every machine caller authenticates by a token it presents, and the
listener asks for no client certificate
([ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)):
garam signs no certificate for a machine caller, and the table of
`certificate_authorities` an earlier release left is dropped
([ADR-0121](./adr/0121-garam-drops-the-retired-certificate-authorities-and-the-deletion-preview-stops-naming-one.md)). A
bot's generation has no legacy cohort: every bot's protected call
waits for an activation (ADR-0118). An operator's shared-secret
credential, its exchange and its enrollment token are gone
([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)),
and so are the supervisor's shared-secret exchange and its tokens
([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)); `machine-token.v1` stays the bot access
token's mint.
Those are callers outside our servers. A program inside them, codehub
as we run it, is to authenticate by a SPIFFE certificate instead, which
is unbuilt (§Programs inside our servers).
A connected cluster is another caller that authenticates by signing
with a private key it holds, as an operator and a first-party service
principal do ([ADR-0184](./adr/0184-a-connected-cluster-is-a-machine-identity-that-registers-once-with-a-one-time-token-and-a-key-it-generates.md)).
Its registration, its exchange, its rotation and their revocation are
built (#2046), and [clusters.md](./clusters.md) holds their current
decisions; the bot-token mint a cluster's token also reaches is the
bot domain's ([bots.md](./bots.md)).
It registers once by spending a one-time token with a key it generated,
which supersedes ADR-0117 in part for a cluster only, because that key
never leaves the cluster. After that it exchanges `private_key_jwt`
assertions under `machine-token.v2`, as an operator does, and it
rotates its key only under its current key's signature. Every cluster
garam reaches connects this way, the one garam's own deployment runs
on included, and garam issues no PEM for a cluster
([ADR-0185](./adr/0185-every-cluster-garam-reaches-aurora-included-connects-by-the-connector-and-its-one-time-token.md)).

**Built in part: one app system replaces the per-kind callers**
([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md),
[apps.md](./apps.md)). Built (#2081): a connected cluster is an
instance of the `garam-bot-connector` app's installation in its
organization, and its registration, exchange, rotation and revocation
are every instance's. An installation exchanges an assertion signed by
a key its app publishes at its JWKS URL, or the service keys file holds
under its app's slug, for the
issuer's JWT of an audience its app lists (apps.md §Current
decisions). codehub is a platform app installed in every
organization, `grn:<org>/iam/installation/<slug>`, and its
deployment key is its app key. An app an organization registers
authenticates by the same two paths. What follows describes the
callers as built.

| Type | Responsibility |
|------|----------------|
| `Identity` | the GRN a live token names, and the token's own serial and dates — which is what the execution fence judges a bot's request by (ADR-0080) |
| `Recheck` | reads again, for one decision, what admitted an identity: its token's dates against the clock, and the organization's record of it |
| `Registration` | answers whether the organization still holds its record of an identity: an operator's record (ADR-0070) or an app's instance |
| `ServerCertificate` | supplies the certificate the listener presents, asked per handshake so a replaced one needs no restart (ADR-0040) |
| `Tokens` | answers what a token a request presents stands for, read for that request beside the record it rests on (ADR-0100) |
| `Evidence` | notes each caller's authentication by path, at most once a minute per caller and path per process, and never fails a request (ADR-0109) |
| `Recorder` | keeps that evidence; satisfied by `platform/internal/machine/postgres` |

A bot, an operator and an instance are the same kind of caller
here and the listener does not branch on which. It asks one question
of each and the branch is in the seam that answers it: an operator is
admitted while its organization still holds the record (ADR-0070), an
instance while its app still holds it, and a bot is admitted by its
assignment and its token's lineage, which its token's read already
joins. What the token asserts is the GRN it was issued to and nothing
beside it: no user row, no session, no membership, so no foreign key on
`users` is touched and no handler taking a `*user.User` changes. The
identity carries the token's own serial and dates as well, which
assert nothing and describe which token authenticated — a bot
token's serial is what the execution fence judges its request by
(§Generation and lineage).

The package holds no store and reaches no database; the one store
beside it, `platform/internal/machine/postgres`, keeps the evidence
§Authentication evidence describes behind `Recorder`. `Tokens` and
`Registration` are seams the composition root satisfies
(`platform/internal/cli/machine.go`): `Tokens` from the domain a token's
prefix names, and `Registration` from `platform/internal/operator` for
an operator and from `platform/internal/app` for an instance. A
token's read joins the record it rests on, so an organization deleting
an operator refuses the next request on a
connection already open (§Tokens) — no list, no responder, just the
record the organization already keeps.

Three kinds of route read them again for their decision:

- **The controller proof**
  ([operators.md](./operators.md) §Controller proof) asks `Recheck` of
  the caller's identity — its token's dates against the clock, then its
  record — and the operator domain proves the controller token the
  caller forwards under `operation-authority.v2`.
- **The execution lifecycle routes** ask `Recheck` of the caller the
  same way, and the bot domain proves the bot access token the caller
  forwards under `execution-fence.v2`: that it names the bot and was
  minted to be shown to the caller. Whether it is valid now and in the current lineage is the
  execution fence's to judge (§Generation and lineage), so an expired or
  superseded bot access token is answered as fenced rather than as unproven.
- **A bot's protected calls** are judged by the execution fence on
  the token's serial and dates as the request's read answered them
  (§Generation and lineage).

Every other route relies on listener admission, which reads them on
every request. `ServerCertificate` is the other seam, satisfied from
`platform/internal/keyfile`, and what it answers with is the certificate
every machine caller verifies garam by: it chains to the one root every
organization shares (ADR-0040), which garam answers as `serverRootPem`
beside every bot access token it mints.

`garam serve machine` is where the listener runs — its own process and
its own port (ADR-0017), terminating TLS itself with the pair it holds
as two paths and re-reads per handshake, the private key under the
owner-only rule `platform/internal/keyfile` holds, and the root that
signed that pair beside them. It terminates TLS itself, so the
certificate a caller pins that root against is the one garam presents
(ADR-0040). It is part of the local Docker stack: the one-shot
`machine-material` service writes its TLS pair and key-encryption key
as the account the image runs as, and the `machine` service serves it
(`deploy/local/docker-compose.yml`, `deploy/local/machine-material.sh`).
The Kubernetes stacks under `deploy/` have the same step — an init
container copies the key material as the UID the listener runs as.

## Asymmetric Operator exchange

**Built at garam; no Operator release exchanges yet.**
[ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)'s
signed client assertions are how an operator obtains a token, the
shared-secret exchange beside them being gone (ADR-0117).
garam's `api/machine.yaml` §exchangeClientAssertion is authoritative
for the exchange's wire and refusals, and §machineBearer for the alias.

- **`exchangeClientAssertion`, `POST /oauth/token`, is the client
  credentials grant authenticated by private_key_jwt under
  `machine-token.v2`.** It reads no `Authorization` header — one
  refuses as `invalid_request` — so a caller holds one credential there
  and falls back to none. Its RS256,
  identity, endpoint audience, lifetime and duplicate-member checks are
  `platform/internal/operator` `ParseClientAssertion` and
  `ClientAssertion.Verify`; the key is looked up by `kid` within the
  `client_id`'s registration alone. Every authentication failure is one
  `invalid_client`, apart from an instance's key garam withdrew on a
  record it still holds, which is told apart with `reason`
  `client_revoked` (`machine.yaml` `OAuthError.reason`).
- **One assertion yields one token on every replica and across
  restarts.** `platform/migrations/000043`'s `operator_assertions`
  primary key, `(operator_grn, jti)`, is spent in the transaction that
  records the token and keeps the jti until `exp` plus the skew. The
  same transaction holds the key's row under the lock a withdrawal's
  update takes and measures the assertion's dates at the database's
  time, so a withdrawal either commits first and the exchange records
  nothing, or waits and deletes the token the exchange recorded. It
  holds the registration's row first, as an issuance does before it
  withdraws or retires a key, so whichever of an exchange and a rotation
  comes second waits for the first to commit, and neither holds a row
  the other is waiting on (#1399). A refused assertion spends no jti.
- **A store write acting for an operator takes that operator's
  registration row first, and a transaction holding several takes them
  in GRN byte order** (`platform/internal/operator/postgres` `Store`).
  - An exchange holds it `FOR KEY SHARE` for the client, and for the
    audience when the token names one.
  - An issuance, a withdrawal and a deletion hold it `FOR UPDATE`.
  - Deleting an organization holds every one of its operators' `FOR
    UPDATE` before its cascade deletes them, by the trigger on `orgs`
    `platform/migrations/000047` defines, after its bots' execution
    rows ([bot-records.md](./bot-records.md) §Tokens in place of certificates
    states why). An audience is an operator of the client's
    organization, so the registrations an exchange holds are among them.

  The `FOR KEY SHARE` holders hold it together. Every other pair acting
  for one operator waits on the registration for the first to commit,
  before either touches a key or a token, and none waits on one
  registration while holding a later one (#1418, #1424). One write
  reaches past the operator it acts for: a deletion also deletes other
  operators' tokens that name it as audience, holding only its own
  registration, and against those operators' writers the order is the
  `token_hash` order below.

  A writer taking it `FOR UPDATE` waits for every exchange in flight,
  and Postgres does not queue it ahead of later shared holders. What
  keeps that wait finite is the exchanges' per-process bound below, so
  a leaked key cannot hold off the withdrawal that answers it.
- **A transaction waits on operator tokens in one statement at most,
  which takes them in `token_hash` order and holds none before it but a
  token the transaction just wrote** (#1424). An operator's deletion
  then waits on the bot access tokens naming it too, holding its operator
  tokens ([bot-records.md](./bot-records.md) §Tokens in place of certificates);
  that cannot cycle, since no holder of a bot access token waits on an
  operator token.
  - A withdrawal's and an immediate rotation's deletion of a key's
    tokens, and a deletion's of every token the operator holds or is
    the audience of, are each that statement. The deletion runs its
    before the registration goes, so the cascades of
    `platform/migrations/000043` and `000041` find none; `000046`
    indexes `audience_grn` for the deletion's.
  - An exchange records its token, trims its key's tokens to the newest
    five live ones, and then sweeps the operator's expired tokens. The
    trim is that statement; the sweep skips a token another transaction
    holds, which that transaction is deleting or a later sweep takes, so
    it never waits.
  - An organization's deletion takes its operators' tokens in its
    cascade's order and waits on none: every other writer of them
    holds a registration the deletion already holds.
- **Token reads join the live key.** A token is resolved with the key
  it was exchanged under unwithdrawn and inside any rollover, so a
  withdrawal, an immediate replacement or a passed rollover refuses the
  next request on a connection already open
  ([operators.md](./operators.md) §Issued PEM identity). A read that
  cannot be made refuses rather than extending a cached proof.
- **`Authorization: Bearer <token>` is the same token as
  `Garam-Token`.** `machine.PresentedToken` is the one reading of that
  header the listener and the routes share, so the alias takes the
  same resolver, operations, contract values and header placement;
  garam's `api/machine.yaml` lists `machineBearer` beside every
  `machineToken` and a test holds the two lists equal. The scheme
  matches case-insensitively, and a `Bearer` value with no token after
  it is refused rather than read as no token at all.
- **One process answers at most 60 exchanges per client address and 10
  authenticated ones per operator per minute**
  (`platform/internal/operator` `ExchangesPerSource`,
  `ExchangesPerClient`), 429 with `Retry-After` past either. Each bound
  is per replica, so at the balancer in front of N replicas the ceiling
  is N times it: 60N per address and 10N per operator
  ([ADR-0178](./adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
  §The per-replica rate limiters). Each exchange holds the operator's
  registration, which is what the bound
  keeps a writer from waiting on for long. The address's count is taken
  before anything is read, so a flood from one address holds back no
  other; the operator's starts once its key verified, so a stranger
  knowing the GRN cannot lock the operator out. The listener terminates
  TLS itself, so the address is the peer's, and clients behind one NAT
  share it. An unconfigured token endpoint answers 503 and issues
  nothing.
- **What tells the cohorts apart.**
  `garam_machine_token_exchanges_total` counts exchanges by method —
  operator private_key_jwt, or a credential it does not recognise — and
  outcome, which `garam_machine_requests_total`
  cannot, since both cohorts present a token afterwards. An idle
  operator shows in no metric; §Authentication evidence is what an
  inventory reads. The counter's `client_id` is the subject the issued
  token names and is empty where none was issued (ADR-0200). Neither
  carries a key, assertion or token.
- The bot's API token, its execution fence and Sherlock's message
  issuer verification remain distinct. `agent-enrollment.v1` admits
  managed placement alone, and nothing admits direct placement,
  [bot-records.md](./bot-records.md) §Common managed and direct enrollment;
  message verification is [messaging.md](./messaging.md).

## Tokens

**Built for an operator and a bot, and the one way a machine caller
authenticates** (ADR-0100, ADR-0118). Each presents a short-lived
token it obtained with a credential garam issued: an operator exchanges
an assertion its key signed (§Asymmetric Operator exchange), and a bot
holds the tokens its assignee mints for it
([adapter.md](./adapter.md) §Token mode). A supervisor's credential
and its tokens went with [garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)
([bot-records.md](./bot-records.md) §What the standalone supervisor
left).

- **A request presents a token**, as `Authorization: Garam-Token
  <token>` or, the same token, `Authorization: Bearer <token>`
  (ADR-0102). The listener asks `Tokens` for that request, and the
  identity it answers carries the GRN and the token's dates. A bot's
  token carries a serial too — `t` and hex — and the execution fence
  reads it: current while the token is inside its dates, minted at the
  bot's present assignee and epoch, and in the lineage the execution
  holds now. An operator's token carries none, so a route reading a
  credential's serial refuses it.
- **The read is per request, not per connection.** A value that is not a
  token's shape is refused before it is read, and a refusal is logged at
  debug: it is the caller's to fix, and only a read that could not be
  made is the listener's anomaly. The composition root satisfies
  `Tokens` from the domain the token's prefix names. An operator's read
  joins the token's row to the registration and its key, so deleting the
  operator or withdrawing the key refuses the next request on a
  connection already open; a bot's joins the bot's assignment and
  execution, so a reassignment or a recovery does. A token minted for
  another audience — a hosted operator it is to be shown to — answers as
  no token here; that operator forwards it in a request body instead,
  for the lifecycle decision it is shown for
  ([operators.md](./operators.md) §Controller proof,
  [bot-records.md](./bot-records.md) §Tokens in place of certificates).
- **The read is bounded.** It runs under `machine.ResolveDeadline`, the
  ten seconds the lifecycle routes hold their own reads to. A read the
  deadline ends — a store waiting on a lock, say — is answered
  unavailable rather than held until the store lets go (#1613).
- **One `Authorization` header.** A request carrying more than one
  while any of them presents a token carries no identity, and the reason
  travels with it, as it does for a token that proved nothing, so the
  handler's refusal says why.
- **Each contract has one value.**
  `platform/internal/machineapi/contract.go` holds the ones the listener
  serves to a token — `operation-authority.v2`, `execution-fence.v2`,
  `managed-enrollment.v2` and `durable-delivery.v2` — and a request
  under another value is refused with 400 naming the one served.
  `standalone-enrollment.v2` went with the spending of a host's
  approval (garam ADR-0335), and the supervisor's exchange with garam
  ADR-0337. A bot access token's mint takes
  `machine-token.v1` and the client assertion exchange
  `machine-token.v2`, and an approval's admission takes
  `agent-enrollment.v1`. The values that travel beside the caller's
  token — an execution token, an operation authority or reference — take
  headers of their own, `Garam-Execution` and `Garam-Operation`.
- **A token reaches the operations garam's `api/machine.yaml` lists
  `machineToken` on.** Every operation lists it but those that
  authenticate by what else a request carries — the client assertion
  exchange and the published message signing keys among them — and a test in
  `platform/internal/machineapi` holds the specification to that. What a
  caller may do there is its identity's: a route reading a credential's
  serial refuses an operator's token. `ConfineApps`
  refuses an instance's token on each its app's machine operations do
  not list, and a connected cluster's app lists none of them: it
  reaches the cluster-connection routes alone, which the same listener
  serves from the interface's own specification (ADR-0186,
  [clusters.md](./clusters.md), [bots.md](./bots.md),
  [apps.md](./apps.md)).

## Browser tokens

**Unbuilt.**
[ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
lets a bot call the browser-facing listener as itself; today that
listener admits a session alone. What a bot will be authorized to
do there is [authz.md](./authz.md) §A bot on the browser-facing
listener.

- **A bot access token whose audience is the browser API.** The bot's
  assignee mints it on `mintBotAccessToken` beside the bot's other
  tokens. A token of one audience is accepted by that audience alone:
  a browser token reaches no machine operation, and the token the
  adapter holds reaches no browser operation.
- **Presented as `Authorization: Bearer <token>`.** Its shape tells it
  from a session's token, and a value of either shape is looked up as
  that shape only.
- **Read on every request, beside the record it rests on**, as §Tokens
  reads a bot's token here: a reassignment, a recovery, deleting
  the operator holding the bot or deleting its organization refuses
  it from the next request. Its lifetime is the bot access token's, and it
  carries no execution token.
- **Bots alone.** The mechanism is a machine token with the browser
  audience, resolved to a subject GRN; ADR-0123 admits bots to it,
  and an operator's token takes no browser audience.
- **Its mint is a credential event of its own kind** (§Credential
  events), with the bot's GRN as subject.

## A declared bot's token

**The exchange is built (#2049) and binds the token to the bot's
process's key (#2078); the bot's mailbox alone accepts the token
(#2075, #2185).** A bot
garam declares and places on a connected cluster is
`grn:<org>/iam/bot/<declaration id>`
([ADR-0189](./adr/0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)),
and its place's connector obtains its token. The claims are garam-bot's
`docs/architecture/bot-system.md` §Authentication at
`18f95d28443ccdb47b1202ce8cf5bd16dc0db2a0`.

- **An RFC 8693 exchange at the machine listener's token endpoint**
  (`platform/internal/machineapi/bot_token.go`). `grant_type` is
  `urn:ietf:params:oauth:grant-type:token-exchange`, `actor_token` the
  connector's own access token, of type
  `urn:ietf:params:oauth:token-type:access_token`, and
  `subject_token` the bot's GRN, of garam's own type
  `urn:garam:params:oauth:token-type:bot`. garam's `api/machine.yaml`
  §exchangeClientAssertion is authoritative for the form and its
  refusals.
- **Garam's audience is the token endpoint's URL.** ADR-0189 decision 2
  has the connector send `audience` as garam's. That value is the
  endpoint's own URL, which a connector already puts in its
  assertion's `aud` (AUTH-1), so neither side is configured with
  another. It is `GARAM_MACHINE_TOKEN_URL`, the same endpoint under
  `GARAM_MACHINE_ISSUER`, or that issuer, byte for byte, and the same
  three are what any assertion at this endpoint names as `aud`
  ([ADR-0214](./adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)). An absent `audience`
  means the same, and any other is `invalid_target`. No scope is defined
  yet, so a `scope` is `invalid_scope` and nothing is implied by its
  absence.
- **A refused actor token is 401, a refused subject 400.** An actor
  token that does not authenticate a connected cluster is
  `invalid_token` with `WWW-Authenticate: DPoP error="invalid_token"`
  (RFC 6750 §3.1), on which the connector mints a fresh one. A subject
  the policy below refuses is `invalid_request` (RFC 8693 §2.2.2), and
  a request outside the exchange's form stays 400. The actor is read
  as every request's token is, and again as the token is written, so a
  key withdrawn meanwhile mints nothing.
- **Only a bot placed on that place by a live `Bot` declaration**
  (ADR-0184 decision 10, AUTH-5). A bot never declared, declared as
  another kind, tombstoned, placed on another record or of another
  organization is refused.
- **The place is an instance whose installation holds
  `iam:bot.host`**, and `act.sub` is the instance's GRN
  ([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
  decision 10). The exchange asks `iam:bot.host` of the actor's
  installation and refuses it 400 `invalid_request` where it is not
  granted ([bots.md](./bots.md)).
- **The token is `garam_bt_` and opaque, accepted for an hour.**
  `bot_tokens` (migration 000087, renamed by 000091) keeps its hash
  beside its `sub`, the bot, by the declaration that places it; its
  `act.sub`, the record; the connector key whose token acted; the
  scope allowed, empty; and its `cnf.jkt` (000092). Its `aud` is
  garam's. A record exchanges at most 600 a minute.
- **The token is bound to the bot's process's key by DPoP**
  ([ADR-0191](./adr/0191-every-token-garam-issues-to-a-bots-process-is-bound-to-that-processs-key-by-dpop.md)).
  The exchange carries, in its `DPoP` header, a proof the bot's
  process signed with its own ES256 key, and is answered `token_type`
  `DPoP`; the key's RFC 7638 thumbprint is the token's `cnf.jkt`.
  `platform/internal/dpop` verifies the proof: its `typ`, `alg` and
  public `jwk`, its signature, `htm` and `htu` against the endpoint's
  method and `GARAM_MACHINE_TOKEN_URL` or the issuer's token endpoint
  (scheme and host case and a default port aside), `iat` within 60
  seconds, and a `nonce` that is the current or the previous five-minute
  period's. A proof without one is answered 400 `use_dpop_nonce` with
  the current nonce in `DPoP-Nonce`, as every answer of the exchange is.
  `dpop_nonces` holds one row per period, made by the first replica to
  answer in it, and at most two. The bot domain spends the `jti` once
  the actor resolved and the bot is placed, before the token is kept, so
  a proof refused for anything else is not spent and a request that
  authenticates nothing writes no `jti`. Spent `jti`s live two minutes
  in `dpop_jtis`, swept by the next spend, so every replica refuses a
  replay. Refusals carry a fixed description per code and the cause goes
  to the request log. A token minted before the binding was deleted by
  000092, and `bot_tokens` refuses an empty `jkt` itself.
- **A token goes with what it rests on, in the transaction that
  withdraws it.** Tombstoning its declaration or declaring another kind
  under its identifier, revoking the connector key it was minted
  under, registering the record again, and deleting the record each
  delete it. A record's expired tokens are swept at its next exchange,
  and a token is live only while its bot is placed on the record.
- **The resource side is reached by `pollBotMailbox` and
  `ackBotMailbox`**
  ([ADR-0194](./adr/0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md),
  [ADR-0205](./adr/0205-a-bot-acknowledges-its-last-message-by-a-call-of-its-own-that-claims-nothing.md),
  [messaging.md](./messaging.md) §A bot's mailbox). The bot
  domain's `ResolveBotToken` reads a live token with the key it is
  bound to, refusing one malformed, past its expiry or whose
  connector key is revoked or past its rollover. `dpop.Presented` and
  `Verifier.Bound` hold ADR-0191 decision 6: the token arrives as
  `Authorization: DPoP`, `Bearer` is refused, and the proof is by the
  token's key, for the request's method and its URL at
  `GARAM_MACHINE_ISSUER`, with `ath` the token's hash, spent once the
  token resolved. A refusal is 401 with a `WWW-Authenticate`
  challenge. The machine listener resolves no `DPoP` scheme itself,
  so a bot's token is no machine identity on any other route.
- **A bot's process exchanges its token for a service token**
  ([ADR-0209](./adr/0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md)).
  At the same token endpoint, with the bot token as `subject_token`
  and a proof by its key carrying `ath`, naming a deployment's
  `audience`. It is answered where the audience is registered in the
  bot's organization (§codehub's principal) and the bot's live
  declaration names that app's service in `permissions.services`. The
  answer is the issuer's JWT: `sub` the bot, `act.sub` the instance,
  at most an hour and no longer than the bot token, with no `cnf` and
  no `sid`. It is a bearer token, the one exception to the binding
  above: the harness in the workspace cannot sign proofs and codehub
  verifies bearer JWTs. Withdrawing the bot stops the next exchange
  and recalls no token issued, and introspection answers it inactive.
  A bot exchanges at most 30 a minute. garam's `api/machine.yaml`
  §exchangeClientAssertion is authoritative for the form.
- **What is not built.** A bot's token reaches no operation but its
  mailbox, and nothing introspects it. A party that verifies
  offline, ai-gateway among them, is to get a narrower
  JWT bound to its audience by a further exchange of the bot's token,
  which lives no longer than it (ADR-0141), and bound to the same key
  (ADR-0191 decision 1, #2027). Each waits for the first consumer.

## A bot's delegated token

**Built in part: a cluster's device exchanges for one; a desktop
does not yet.** `signer.Key.SignDelegation` and
`identity.Issuer.IssueDelegation` sign the claims below and refuse a
lifetime past 600 seconds, an empty `act.sub` or `cnf.jkt`, no scope
and `act` nested past four; the caller decides the audience. The
machine listener's token endpoint issues one to a connected cluster's
instance for a bot of its organization placed on it
(`bot.MintDelegation`), an exchange told from the two older ones by
`actor_token_type` `urn:ietf:params:oauth:token-type:jwt`. Whose bot
it is is read by the path that asks, and at each request the token is
presented with: a cluster's from the declaration placed on the asking
instance, so its `sub` is the organization and never a person
(`identity.Issuer.DeclaredOwner`), and a desktop session's from the
registration, the member who made it while they are still a member, or
from a personal bot's record, its person
(`identity.Issuer.RegisteredOwner`). A bot switched off is refused
`invalid_request`
([ADR-0368](./adr/0368-a-persons-bot-is-a-record-under-root-whose-identifier-garam-draws-one-bot-is-switched-off-by-who-may-register-it-and-the-exchange-refuses-a-bot-switched-off.md)). Those two older exchanges
still answer for a bot switched on, and refuse one switched off as they
draw each token, as the connection token route a cluster asks does; a
token drawn before the switch lasts to its expiry. Every other bot's
tokens are §A declared bot's
token's, which name the bot as `sub`. The answer's `token_type` is
`DPoP` for every audience until an app's record says whether it checks
proofs. An instance's registration records its workload identity, and
cluster-connection's workload identity route replaces it (interface
4's REG-9 and WID-1 to WID-5); an instance with none recorded is
refused.
[ADR-0362](./adr/0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decides the target and garam ADR-0367 the client's side.

- **The owner is `sub` and the bot is `act`.** The token is the
  issuer's JWT: `sub` the owner's GRN, a person's or an
  organization's; `act` the bot's GRN under the issuer, a nested `act`
  a record no decision reads; one `aud`; at most 600 seconds; `scope`
  of the audience's action names; `client_id` the device that asked,
  an instance or a desktop's client, which is where the place that was
  `act.sub` goes; `org` where the bot is under one; and `cnf.jkt`.
- **One exchange for every audience.** `subject_token` is the device's
  access token, a desktop's session's at the issuer's token endpoint
  or an instance's at this listener's, and `actor_token` a bot
  assertion the device signs, naming the bot and the key to bind.
  garam reads the owner from the bot's record. The opaque
  `garam_bt_` token, the second exchange behind it and the unbound
  service token go.
- **Six checks before a token is signed**: the subject token and its
  owner's standing, the device, the bot switched on and of that owner
  at that device, the audience, each scope, and a key to bind. At a
  cluster's exchange the audience is a deployment the bot's
  declaration names a service of, whose scopes are inside that
  deployment's (apps.md §Current decisions), or garam's own, the issuer's
  identifier, which needs neither and whose scopes are
  `iam:message.send`, `iam:document.read`, `iam:document.comment`,
  `iam:document.write` and the five reads its contacts take
  (`garamActions` in `platform/internal/bot/delegation.go`), listed by
  name
  ([ADR-0382](./adr/0382-a-clusters-bot-is-signed-a-token-for-garams-own-routes-by-the-issuers-identifier-and-a-listed-action-with-no-deployment-or-declared-service.md),
  [ADR-0388](./adr/0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)). Each
  answer is a credential event (§Credential events), which records no
  exchange today.
- **The key is held outside the workspace.** The bot's egress gateway
  makes it, its broker signs the public JWK into the bot assertion,
  and no bot is pinned to one key. The answer says whether the audience's app checks proofs.
  The bot's runtime keeps its process's key for its own calls here.
- **Three switches**: the owner stopped, the device cut, the one bot
  switched off. The exchange reads each, and garam's own routes read
  them on every request: the bot mailbox, a message post, the
  connection token and the browser-facing routes that read `actor`
  take the token under `DPoP` beside a proof of its key and read the
  owner's standing, the device and the bot's switch each time
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)).
  A live stream reads them again at each keep-alive, with the key the
  device asked by: it closes where the desktop's session holds none, or
  a key of the cluster's instance was withdrawn since the token was
  issued. The token's expiry alone closes no stream.
- **Decided, not built: the token opens what manages an organization**
  ([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)),
  with the actions of the one operation it is asked for and never
  `iam:org.delete`. The place that asks says how the turn began and
  whether it read outside content, and the token carries it. A secret an
  operation issues is not answered to it. An app's or operator's key, or
  a registration token, is put in or issued only by who may do what that
  identity holds in the organization, and one a bot put in is withdrawn
  when the bot is switched off, its registration ends or its owner
  leaves.
- **An organization's bot is issued a token only for an audience that
  sends the actor**, which an app's record says ([apps.md](./apps.md)).
- **A cluster's instance proves itself by a workload identity**, one
  of two its registration names: a projected ServiceAccount token of
  the cluster's own OIDC issuer, the operator's default, or a SPIFFE
  SVID of the cluster's own trust domain. garam hands a cluster no
  SVID of ours (§Programs inside our servers). The registration
  records the issuer or trust domain, the one subject, and up to eight
  public keys, which the instance sends again, signed by its live key,
  to rotate them; garam fetches no key from a URL the organization
  names. The token's audience is the token endpoint; `iss`, `sub`,
  `aud`, `iat` and `exp` are checked, under an asymmetric algorithm
  alone, and it lives at most an hour, since a projected token lives
  at least ten minutes and a replayed one obtains nothing without the
  device's access token and a fresh bot assertion. An X.509-SVID is not taken: it would need mutual TLS on
  the machine listener, whose callers present bearer tokens.

## The run a bot's token is for

**Built in part: a run of a chat turn, of the owner's own or of given
work, the claim and its checks. A run for a connection call's answer is
not built** ([ADR-0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md) decisions 1 to 3 and 11).
`platform/internal/botrun` holds the rows, and `identity.Issuer` reads
them.

- **A row of `bot_runs` is one piece of work a bot is at**: whose, at
  which instance or desktop session, of which kind, whether outside
  words are in it, and how it ended. It holds no word. Who asked for it
  is `bot_run_askers`. A trigger refuses to lower the mark or to undo an
  end, whoever writes.
- **Every policy question about a bot in its run is asked of who asked
  in it too** (ADR-0475 decision 6). The request holds the run it was
  accepted with, and the client every question goes through puts the
  question to each asker beside the bot's own parties
  (`platform/internal/asking`), so no route does it itself. A chat
  turn's askers bound what manages an organization alone. An owner's own
  turn asks nobody else unless somebody other than the owner asked in it,
  and then it is bounded as a run of any other kind is: in every action
  but the reach of a connector. A run that goes by itself and whose
  askers cannot all be named is refused when its token is accepted. An
  asker's question is asked without recording a refusal under their name.
- **Where no policy question decides, a bounded run is held here too.**
  A task, its comments and its questions are given where each who asked
  is in the task, by a row of their own or as the owner of a bot that
  has one, and lists, counts and pages are cut of those alone. The task
  the run is on (`bot_runs.task_id`) is read as the bot is. Rows of the
  Inbox have no such exception, and neither has a message: **the
  exception for a row or a message comes with the change that records
  it on the run.** The bot's memory is the bot's: neither the
  organization's question of a memory route nor that of a page in the
  memory is put to who asked, and whatever else the request asks is.
  What is the bot's own by a relationship nobody else is in — its mail,
  chats, rooms, notices and what was shared with it, and rows of the
  Inbox that are of no task or of no organization — is given to no run
  somebody beside the bot and its owner asked in. `heldOperations` in
  `platform/internal/api` says of each operation a bot's token takes
  which of these keeps it, and one it does not name is refused as the
  bot's own.
- **A chat turn's hand-out makes one**, in the transaction that claims
  the turn, and `pollBotChat` answers its ID. The run ends with the
  turn: a trigger on `bot_chat_turns` ends it as the turn completes or
  is deleted, and tells it to stop as the turn is stopped. A turn handed
  out again has another run, and the earlier one is cut off. A turn
  given back before it began keeps no run.
- **A desktop begins, renews and ends a run of its owner's bot**
  (`beginBotRun`, `renewBotRun`, `endBotRun`) with the owner's session
  and no other credential, and begins and renews none of a bot switched
  off. The run stands while it is renewed within two minutes. One that
  was cut off may be gone on from once, by the same session, and its
  mark is taken along; one still open is ended so by the request. A
  session holds at most 100 open for one bot (`botrun.MaxOpen`), and the
  next is refused with 429.
  The desktop also says whether the owner themselves sent the words of
  the turn (`byPerson`), which garam cannot check. The run keeps it, one
  that goes on in its place has it too, and it gives no right: a
  connection for a person's own turns is to read it, and none does yet.
- **A token names its run in the claim `bot_run`**, taken from the
  assertion. The exchange, each request, a stream's keep-alive and
  introspection read the row: it is of that bot at that place and has
  not ended, nor was told to stop 30 seconds ago, or the answer is
  `bot.run_over`. Introspection answers the run. A run nobody wrote the
  turn of is given a token for garam's own audience alone.
- **A place names its runs from the first one on** (`bot_run_places`).
  An instance or a desktop session that never named one is answered as
  before, and an instance's record says since when it does
  (`namesRunsSince`). Afterwards a token without one is refused with
  `bot.no_run`, and so is the cluster bot's service token (§A declared
  bot's token), which can name none. The one token issued without a run
  is for garam with `iam:message.send` alone. A cluster bot's process
  polls, reports and replies with it, and a desktop's hub reads, takes
  and answers the bot's mail, reports its presence and records who opened
  its mailbox. It opens those routes alone, and what it writes bears the
  mark. An app connection's token takes that of the run.
- **A registered bot's own credential is refused alike** once its owner
  began a run of that bot, but for five routes (`betweenRuns` in
  `platform/internal/api`). A hub asks four while the bot is at no work:
  its presence, its mail, taking it, and who opened its mailbox. The
  fifth is an app connection's token for its gateway.
- **A person has a place go back to an earlier release**, after which
  what names no run is answered as before its first. Who may change an
  instance does so for its connector (`forgetInstanceBotRuns`), and the
  owner of a registered bot for their desktop
  (`forgetRegisteredBotRuns`), which forgets the bot and each session of
  the owner. Both take a person's session alone and are a line of
  `org_changes` where anything was forgotten. The next run names the
  place again. A registered bot's record says since when
  (`namesRunsSince`).
- **A server that reads no runs answers no bot of an organization**, but
  `unavailable`: it could not tell a place that names its runs.
- **Two switches keep given work from starting a cluster's bot** (ADR-0475
  decision 11): the bot's (`bot_work_settings`, `updateBotWork`) and its
  organization's (`updateOrgBotWork`). No row is on. A bot whose
  declaration names a subscription is off whatever its row says, as
  garam does not know who signed in with it. A row stays when how the
  bot reaches its model changes, since deleting it would turn on a bot a
  person turned off, and goes with the declaration. Nothing asks the
  switches at a hand-out yet. The hand-out of given work is to ask
  `botswitch/postgres.Store.Held` in the transaction that makes the run,
  before it locks a turn, which holds both switches, so a stop pressed
  meanwhile waits and then reaches the run. Turning one off tells the
  open runs that nobody's turn began to stop, and writes the stop on
  their turns.
- **Who may give a bot work is the rule on `iam:bot.chat`** (ADR-0475
  decision 12,
  [ADR-0502](./adr/0502-which-guardrail-says-who-may-give-a-bot-work-is-read-from-its-text.md)). A choice of members and teams is one guardrail of the bot, written
  through the policy service as the person who chose, so the service
  decides what they may change: taking it away or rewriting it is a
  loosening (ADR-0473), which an administrator it leaves out cannot make.
  Which policy it is is read from its text, and nothing else keeps the
  choice. `getBotWork` reads it, and the other rules that bear on a chat
  with the bot, for who may read policies. A rule it cannot say as a
  choice, its own text changed by hand included, is answered as written
  and `updateBotWork` leaves it. A choice names at most forty members
  and teams together, and one is made for a bot at a time, from what was
  last read of it.
- **A registered bot starts on what was given to it when its computer
  asks** (`beginBotRun` with `rows`, from the owner's session;
  `givenwork.Desk`). It finds them by `listBotInbox`. The rows are weighed
  and who asked is asked as for a cluster's bot, and the limits are the
  same. Whose work the owner takes is the computer's to judge: a run it
  ends `not_chosen` or `not_begun` leaves its rows waiting, and
  `not_chosen` counts in no limit of the organization or the bot unless
  the run is marked. One garam had told to stop is set aside instead, for
  who asked to restart. The organization's switch is of clusters' bots and
  does not hold it; the computer has its own.
- **The rows of the answers to what a run asked start the run that
  follows it** (`botrun.Follow`). It takes the asking run's kind, askers
  and task, and counts in no limit of starts. The mark and the greatest
  depth are those of every run garam knows to go with it: the runs of its
  conversation, those that went on in place of one another, and those
  begun for one another's calls. What the server cannot know of, as a
  turn of the owner's between the ask and the answer, the computer says
  with `outside`. Every waiting row of one asking run is named together,
  with no other row, and none starts while that run or a run already
  begun with one of them is open. On a task it starts, and goes on, only
  while the task is still the bot's work. A row that can start nothing any
  more is closed: put away, or its asking run told to stop or kept no
  longer, or its task done or another's. A call a person sends again
  leaves its row waiting anew. It goes on in the conversation where its
  askers may, and otherwise begins a new one. One ended `not_chosen` or
  `not_begun` leaves the rows to start again.
- **A run of given work is split from another for a worker**
  (`beginBotRun` with `splitFrom`, garam ADR-0505 decision 22). Who
  asked, the mark, the depth and the conversation are those kept of the
  run named, and a mark on any run of that conversation marks it. The run
  named is of the same bot and session, was not split itself, and stands
  or ended as `done`, `failed` or `stopped`. A write of the task reaches
  such an ended run for the hour of given work: who wrote is among its
  askers, and one told to stop is split from no more. A stop of it, ended
  or not, stops every run split from it, and a stop of a split run stops
  that one. A split run takes no row, counts in no limit of starts and in
  the open runs of its session, and counts the hour from the first run.
  A transaction that stops several holds the run before those split from
  it.
- **A bot's Inbox says what may still start it** (`listBotInbox`): each
  row says `started` and `outside`, and `started=false` is read before
  the list is paged. A row whose words garam cannot read is `outside`.
- **A task says how a bot's start on it stands** (`Task.start`), to
  whoever reads the task. It is a run nobody typed that stands on it,
  and else what waits in the Inbox of the bot the task is with. Of why it
  waits, a reader is told `starting`, `turn` and `limit` with when; what
  holds it for another reason is answered to nobody by this value. A
  refusal at a limit is kept on the row it refused. It says nothing of
  who asked or of what a run does.
- **A person sees and stops a bot's runs** (ADR-0475 decision 11):
  `listBotRuns`, `getBotRun` and `stopBotRun` take a session alone. Who
  asked for a run, and who may configure the bot of one nobody's turn
  began, are told who asked, the mark and the task it is on, the task
  where they may read it. Anybody else who may chat with the bot or
  configure it is told that it runs and no more. `botrun.Board` keeps
  the rule, which `listBotRuns` asks in its query so that a page is
  full. A stop is written on the turn and then the run, and who asked
  stops it with the policy service asked nothing. A suspended member is
  refused as one who left.
- **A person has a cut off or set aside run wait again**
  (`restartBotRun`), where it asked for it and may still chat with the
  bot. A run with rows to wait again is restarted once, and what waits
  goes the way a hand-out takes it.
- **A run one of whose askers may no longer give work is told to stop**
  (ADR-0475 decision 11). A suspension or removal of a member, and an
  account asked to be deleted, stop in their own transaction. The right
  to chat is the policy service's, so `serve machine` asks it every 30
  seconds of the askers of every open run but an owner's, each person
  and bot once, as a probe. It first stops the runs of an asker who
  cannot be named, which needs no question. A run that fails or whose
  question gets no answer goes on until a later pass. The connection
  calls that wait in a run so stopped end as `asker_gone`.
- **An automation of a cluster's bot is its maker's**
  ([ADR-0500](./adr/0500-an-automation-of-a-clusters-bot-is-one-sealed-row-that-the-bot-makes-off-and-its-maker-turns-on-in-the-press-of-its-card.md)):
  `platform/internal/automation`, served by
  `platform/internal/api/bot_automation.go`. Its words are sealed and answered to its maker alone. Who may
  configure the bot is told that it is there, and turns it off or deletes
  it, which is a line of the access log. The bot makes and changes one
  only at a chat turn that one person wrote with no outside words in it
  and that was not told to stop, and it is then theirs and off until they
  press its card. One goes with its bot, its maker's account and the
  organization, and is not in the file of the organization's data. Its
  maker deletes it also once they may chat with the bot no more.
- **`serve machine` starts an automation at its time**
  (`platform/internal/automation/start.go`, every 10 seconds). The
  policy service is asked of its maker first, and then one transaction
  holds the row, writes the instruction into the maker's chat with the
  bot and sets the next time, so that any number of processes start it
  once. Times it missed are one. It is turned off in place of started,
  with why, where its maker left, is suspended or may not chat with the
  bot, or the bot is on a subscription. A switch that is off leaves it
  due. Where no process began its last turn, none is written.
- **Its run is made as its turn is handed out**, of the kind
  `automation`, asked for by its maker. It begins with the mark of every
  run there was of that chat, and counts toward the limits of an hour.
  `getBotRunState` says of it what the automation allows as it stands
  then, and nothing where it was deleted or is off.
- **A bot may wait for a time** (ADR-0475 decision 14):
  `platform/internal/botwait`, served by
  `platform/internal/api/bot_wait.go` to the bot alone, at a run of it.
  A run reaches the waits of its own conversation: a chat's are those
  made in the chat with that person, and a task's those of that task. One
  is for a minute to 30 days ahead, and a bot has 30 at once. A run at
  the end of its chain makes none. Nothing looks for those that are due:
  the bot's poll begins them, and hands each out as a turn of the kind
  `wait`. Its run goes on with the conversation and the task of the one
  that made it, for the same people, one deeper, and begins with the
  mark of every run of that conversation. The policy service is asked of
  each of them as of given work. Where one may not any more, it ends
  with no word of it in a chat.
- **A connector asks whether a run stands** (`getBotRunState`), of the
  bots placed on its own instance. One told to stop does not.
- **`serve machine` ends every 30 seconds** what is not renewed, whose
  place went, or that was told to stop and did not end, and deletes a
  run 90 days after its end.

## The mark of outside words

**Built in part: the mark, and what a run is answered by it. The mark a
conversation or a task hands from one run to the next is not built**
([ADR-0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md) decisions 4 and 5).

- **A column `outside` says whether outside words are in a row** of a
  page, a page's comment, an upload, a message, the mail of a bot, of a
  seat that no bot is in or of a team, a task and its comments, questions
  and answers. NULL is not known, and is read as true. What is written
  into a page beside its row, such as a live edit or an answer, marks the
  page. An upload bears the mark of whoever began it, sent a part or
  ended it, and hands it to its page. Each write of a task but a comment
  marks the task, so its mark holds for its moves too.
- **What was there before the column** is false where people alone wrote
  it, in the organization still or not, and not known anywhere else.
- **Triggers set it by who writes**, which the transaction's setting
  `garam.writer` says and `platform/internal/outside` carries from the
  request: a member's own session and garam itself write false, a run its
  own mark, and anything else NULL. A job that only moves words, as mail
  that waited at a seat, names nobody and keeps the marks. A run's row is
  locked for the write, so its mark does not rise in between. Nothing
  lowers a mark, and sealing the same words again changes none.
- **A table says what each operation that takes a bot's token gives**
  (`botOperations` in `platform/internal/api`): nobody's words, or words
  with a mark each. What is not in it is as marked, and a test fails for
  an operation that is missing.
- **A run a person began is marked before it is answered marked words.**
  One nobody wrote the turn of is not given them: a list leaves them out
  and says how many in `Garam-Outside-Left-Out`, one thing is refused
  with `bot.outside_words`, and a write is answered what it sent. A write
  into a page's task answers every run that is not marked so, as the
  words of such a task have no mark each. The mark is read in one
  statement with the words, or after them. A handler that says nothing of
  the mark of its answer is answered as an internal error, for a run
  alone.
- **Such a run writes no task that is marked**, since a write answers the
  whole task. It is answered one it marked itself, as long as nobody else
  wrote to it meanwhile.

## The issuer

**Built for a CLI session (#1757).**
[ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
makes garam an OIDC and OAuth issuer, so a service that garam does
not deploy can learn who is calling. A session stays a server-side row
only garam reads, and the exchange is what turns one into anything
else.

- **What is built.** Only a CLI session's access token is accepted as
  the subject: a bot's browser token (§Browser tokens) is unbuilt,
  and a browser session's cookie is refused as any session that is not
  a CLI's. An installation (`grn:<org>/iam/installation/<slug>`)
  authenticates at introspection and at the exchange from the public
  keys of its app's slug, from `GARAM_IDENTITY_SERVICE_JWKS_URLS` or
  `GARAM_IDENTITY_SERVICE_KEYS_FILE` (deployment-contract.md §The
  identity issuer is off until it is named), by an assertion whose jti is spent in
  the database, so a replay reaching another replica is refused. Each
  route bounds a source by the operator exchange's constants, in a
  limiter of its own in each process. Which audiences it is answered
  for, and whether it introspects, its app's record says (apps.md
  §Current decisions): codehub is both an audience and an app that
  introspects its own tokens. The signing key is the policy feed's
  `GARAM_POLICY_SIGNING_KEY_FILE`, held by the machine listener too.

- **A standard issuer, its key replaced with two published.**
  [ADR-0334](./adr/0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md):
  an OIDC library verifies a token from the discovery document alone;
  a token names `org` where its subject is under an organization; a
  second key (`GARAM_IDENTITY_SECOND_KEY_FILE`, until
  `GARAM_IDENTITY_SECOND_KEY_UNTIL`) is published and accepted beside
  the signing key while one replaces the other, in the order
  deployment-contract.md §The identity issuer is off until it is named
  gives (`platform/internal/identity/issuer_test.go`).

- **An exchange, not a new credential.** A CLI session's access token or
  a bot's browser token (§Browser tokens) is presented as an RFC 8693
  `subject_token` of the access-token type, naming one audience. The
  answer is a JWT of at most 300 seconds, never longer than the
  subject's session, that the client holds until it lapses and then
  exchanges again. A refresh token, an ID token and a machine token are
  refused. `requested_token_type` is absent, or names that JWT as the
  access token or as a JWT
  ([ADR-0433](./adr/0433-the-exchange-of-a-session-takes-a-requested-token-type-that-names-the-token-it-issues-as-an-access-token-too.md)).
- **Bound to one service.** The audience is one of a closed static
  list held in code, `policy` and `codehub` first; an unknown one
  refuses. A service verifies the token offline against the JWKS and
  introspects (RFC 7662) only for an action that cannot wait out the
  token's life, authenticating as codehub's installation does, by a
  `private_key_jwt` assertion, and for tokens of its own audience
  alone. A bot's service token is the exception to this list and to
  the two entries around it (§A declared bot's token, [ADR-0209](./adr/0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md)).
- **Claims.** `iss`, `sub` as the subject's GRN, `aud`, `iat`, `exp`,
  `jti`, and `sid`, the id of the row the exchange read. No
  organization is named, since tenancy is the membership the policy
  service reads.
- **A service's own caller token** comes from the machine listener's
  `exchangeClientAssertion` (§A platform app's principal): the assertion
  signed with the service's deployment key, `audience` `policy`
  requested, the issuer's JWT with `sub` its installation
  returned. The browser-facing token endpoint takes no
  client-credentials grant, and the machine listener's existing
  `POST /oauth/token` is unchanged.
- **One signer.** The key, the profile and the JWKS are the policy
  service's token profile
  ([ADR-0138](./adr/0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md)),
  and a caller's own `aud=policy` token is this issuer's first case.
- **A revoked subject refuses its next exchange**, because the
  exchange reads the row when it is asked. A token already issued
  lives to `exp`, so an offline verifier sees a revocation within 300
  seconds and the skew, and an introspecting one at once.
- **Off with no signing key.** No endpoint is registered and no other
  path changes.

Where its endpoints are served is
[api-surface.md](./api-surface.md) §The issuer's endpoints.

## A platform app's principal

**Partly built (#1758, #2085); the rest is unbuilt.** codehub
(§codehub's principal) is the one platform app.
[ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
makes it an automatic installation of every organization,
`grn:<org>/iam/installation/codehub`. Built: the installation, written
with the organization and by migration `000097` for each that existed,
and an exchange that answers it the issuer's token for the policy
service (§The issuer). Its app record lists its machine operations and
its fixed policies ([apps.md](./apps.md)). Unbuilt: the hour-long
machine token, its revocation and re-issue.

- **One per organization.** The platform writes it with the
  organization and a migration writes one for each existing one. No
  route creates or removes one, and the organization's deletion takes it
  by cascade.
- **One deployment key for every organization.** The app holds the
  private half in an owner-only file. The listener is configured with
  the public JWKs of each platform app under its slug, read per
  exchange, at most two per app for a rotation; nothing on either
  listener issues or withdraws them. The file is re-read and re-parsed
  on every authentication, so removing a compromised key takes no
  restart, and a file that is gone or no longer parses refuses every
  installation as unavailable (503), not as a bad client.
- **The signing algorithm is RS256, and only it.** A service key is an
  RSA public key, and an assertion's protected header names `alg`
  `RS256`, a `kid` that is the key's RFC 7638 thumbprint, and the
  `typ` the next bullet gives; any other algorithm is refused as a
  bad client. A caller cites this bullet for the accepted algorithm,
  which is the operator exchange's (§Asymmetric Operator exchange),
  and for every service's keys alike.
- **The assertion form (#1820, ADR-0214).** For an installation, `aud`
  is the issuer identifier (`GARAM_IDENTITY_ISSUER`), RFC 10070 §4's
  form, and at the exchange also a name of the token endpoint, accepted
  with `typ` `client-authentication+jwt` or `JWT`, since the RFC advises
  against rejecting an untyped assertion. At introspection the URL of
  that route, the form of ADR-0102 that #1811 accepted beside it, stays
  withdrawn. An `aud` naming two, a list or any other string is refused
  as a bad client, whichever `typ`. The operator exchange takes neither
  the issuer form nor the new `typ`: its `typ` is `JWT` and its `aud`
  the token endpoint's names. At the exchange, and not at introspection,
  an installation's may name those too
  ([ADR-0214](./adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)).
  Where neither the identity issuer nor a token URL is configured an
  installation's assertion is accepted for nothing.
- **The exchange is `exchangeClientAssertion`** under
  `machine-token.v2`, with the installation's GRN as
  `client_id`, `iss` and `sub`, and the key found by `kid` among the
  service's configured keys (§Asymmetric Operator exchange holds the
  rest of the profile). Built for the request naming `audience`
  `policy`, answered the issuer's JWT of at most 300 seconds; any
  other audience is refused. The hour-long token with its own prefix
  is unbuilt.
- **Two answers to an assertion that does not admit (#1811).** Every
  failure to authenticate, an unknown service, an unknown `kid`, a bad
  signature, a wrong `aud`, a replayed `jti` and an expired assertion,
  is 400 `invalid_client`. One case is told apart: an assertion signed
  by a key configured for its service, timely, whose `client_id`
  names an organization garam holds none of, is 400
  `unauthorized_client` (RFC 6749 §5.2), so a service that serves many
  organizations tells a refusal of one request from a key that is
  wrong, which for it is an outage. It is answered only after the
  signature verified, so a caller without the service's key learns of
  no organization, and it spends no `jti`. An installation gone from an
  organization that exists is not that case and stays
  `invalid_client`. Both routes answer so.
- **Read on every request** joined to the installation's record and its
  incarnation, with the key still configured, so a revocation, a
  removed key or the organization's deletion refuses it from the next
  request.
- **The machine listener alone.** Its token reaches `postMessage` to
  a bot of its organization, `getMessageStatus` for a message it
  sent and `getIdentity`, and nothing else; it takes no browser
  audience (§Browser tokens).
- **Revoked and re-issued by a server command**
  (`garam installation revoke|reissue <grn>`), never by an
  organization. A revoked installation is refused new tokens and holds
  no fixed policy; a token already issued lives at most 300 seconds.
- **Recorded under its organization.** Its issuances and refusals are
  credential events and its exchanges authentication evidence, with
  the installation as subject.

## Authentication evidence

**Built**
([ADR-0109](./adr/0109-each-machine-callers-last-authentication-by-each-path-is-kept-in-postgres-for-the-g3-gate.md)):
the record of how each caller has authenticated by each path, which
ADR-0118 read before the certificate path went. This section covers
what records it.

- **One row per caller and path** in `machine_authentication_evidence`
  (`platform/migrations/000052`). The paths written are `token`,
  `exchange_shared_secret`, `exchange_private_key_jwt`, `bot_mint` and
  `audience_token`, and `machine.Path` names them; a `certificate` row
  an earlier release recorded stays, and the inventory reads it. A row
  holds when its
  path was first and last seen. For an issuance it also holds when the
  last recorded token expires and the last refresh, meaning an issuance
  made while that token was still accepted. No column holds a credential
  or any part of one.
- **Recorded where each path is decided.** `identify` notes the
  token path of every request it hands an identity. The
  exchange and mint handlers report what they issued through
  `machine.ReportIssuance`, and `recordIssuances` in
  `platform/internal/cli/machine_token.go` records it under the path the
  route and credential prefix name. A refused issuance reports nothing.
- **Best effort and coalesced.** One write per caller, path and process
  a minute, bounded at a second. A failed write is logged and the
  request goes on.
- **Kept until the tenant goes.** Rows cascade from the organization,
  and a deleted caller's rows stay as the evidence that it stopped.
- **A restart is not visible here.** It stays with joint acceptance
  (#1495).
- **The read is `platform/internal/machine/postgres/inventory.sql`**,
  run with `psql -f`. It is authoritative for the cohort each caller is
  counted in and for what an idle caller looks like: a registered row
  with every path empty.

## Credential events

**Built**
([ADR-0114](./adr/0114-every-machine-credential-issuance-renewal-and-refusal-is-an-audit-event-read-on-the-subjects-own-read.md)).
Every issuance and refusal of a bot access token is one row of `audit_credential_events` (`platform/migrations/000054`;
`000056` dropped the operator credential and enrollment token kinds with
them), held by the audit domain ([audit.md](./audit.md)); a row an
earlier release wrote for an operator certificate stays. The rows of a
supervisor, and of a supervisor's certificate or credential, were
deleted by `platform/migrations/000160_supervisor_rows_removed.up.sql`
once garam#3081 had withdrawn the `supervisor` GRN type, and the
stored kinds no longer admit either
([garam ADR-0345](https://github.com/garamsh/garam/blob/a7fc959542f7a9155a47bf08e83b19160c139598/docs/architecture/adr/0345-the-bots-a-supervisor-held-and-a-supervisors-credential-events-are-deleted-and-the-credential-kinds-name-no-supervisor.md)). Unlike the evidence above, it is a record and not a
sampling: one row per answer, none coalesced.

- **What a row says.** The subject, the credential, `issue` or `renew`,
  issued or refused, whether an issued answer replayed an earlier
  identical one, a refusal's error kind, and for a token when it was
  minted and until when it is accepted. No column holds a key, token,
  credential or certificate.
- **Where it is written.** `MintBotAccessToken` on this listener, after the outcome and before the
  answer, through the `CredentialAudit` port it declares
  (`WithCredentialAudit`). The browser-facing listener issues no
  machine credential and records none. A
  write that fails is logged with the event's fields and the answer
  stands.
- **A refused use of a bot's delegated token** is a row of the
  `bot_delegation` credential with action `use`, naming the owner, the
  device and the audience, written by the route that refused it once
  the bot was read; an accepted use writes none
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)). A message a bot posts by that token names the
  owner it acted for in the send event ([audit.md](./audit.md)).
- **What it does not record.** A refusal no subject is attributable
  to, and a refusal of the member asking. Nothing issues a supervisor's
  credential since garam ADR-0335, and nothing refuses one since garam
  ADR-0337, so neither is recorded. Token exchanges are not recorded
  yet.
- **The read is `listCredentialEvents`** on the browser-facing
  listener, one subject at a time, newest first, on that subject's own
  read ([api-surface.md](./api-surface.md) §What decides the rest).

## Generation and lineage

**garam's half is built, and so is the adapter's.** The adapter
carries the execution token its lifecycle authority obtained
([adapter.md](./adapter.md) §Activation and runtime status). The
Operator control service serves that adapter-facing contract, as the
standalone supervisor removed by ADR-0328 did
(`garamsh/garam-agent-operator`
`ad444ede20c83992701fd563e7a0c916827979a4`, `internal/execution`).
Acceptance with each, joined to garam and Sherlock, is recorded as
verified on #1157 and #1180; #1157 left scenario 5's managed move to
`garamsh/garam-agent-operator#296`. Until a
GRN's first activation its protected calls are refused, since it holds
no token for them to carry (ADR-0118).

ADR-0078 adds two questions a bot's state-changing call answers per
request rather than per connection, so an open connection loses them
the moment they change:

- **Is this the active generation?** The call carries the token of the
  activation of its current generation, in `Garam-Execution` beside its
  bot access token. A missing token is refused, and so is one an
  activation, a deactivation, a recovery or a reassignment ended, or
  one the bot was never activated with (ADR-0080).
- **Is this bot access token current?** It must be inside its dates by the
  database's clock, minted at the bot's present assignee and epoch,
  and in the lineage the execution holds now. The token is the one the
  request's read resolved; nothing in a body names it.

Claiming, renewing and completing a message, posting one, reporting
runtime state and forwarding a turn event each ask both inside the
transaction of their own write, so the answer holds when that write
commits (ADR-0080). Reading a sent
message's state writes nothing; it asks both in the transaction of its
read, so a refused caller reads nothing. `getIdentity` asks neither.
The routes and their schemes are garam's `api/machine.yaml`'s, under
the `executionHeader` scheme each declares.

The hosted control service is a lifecycle caller. It activates,
deactivates, inspects and recovers a bot's execution on the routes
tagged `execution` in garam's `api/machine.yaml`, which is
authoritative for their wire and their `execution-fence.v2` contract
value; these routes answer no other caller since garam ADR-0337
([bot-records.md](./bot-records.md) §What the standalone supervisor
left). The hosted control service alone creates a managed
bot, on the route tagged `enrollment`, authoritative for its wire and
`managed-enrollment.v2`, and prepares and admits one under
`agent-enrollment.v1` on those tagged `bot-enrollment`, which take its
token alone. Each request rereads the caller's token and registration;
each but creation and admission rereads its grant and current
policy too, and those reread
the member's `iam:bot.create` reference instead, or for a replacement
the `iam:bot.replace` reference whose grant must cover both the
controller the bot is on and the one it moves to (ADR-0107). A
bot's own token and a controller's are refused. Activation,
deactivation, recovery, creation and admission are each bounded by a
ten-second server deadline over both their authority reads and their
write, and past it answer unavailable without saying whether the write
committed (ADR-0080). Introspection answers a forwarded token's standing
and a generation's from one snapshot; a 200 is a status answer, and only
`credential` and `generation` both `current`, with the expected binding,
is positive. The credential's GRN still answers who is calling; these
answer whether that caller is still the one allowed to act.

## codehub's principal

**Built on the platform's side (#1811) and on the policy service's,
which serves codehub as a caller with a `Codehub` manifest
(58f914d105a4c9db22eea5586152ec8bb50bcbce).** codehub, a service garam
does not deploy, acts in an organization as its automatic
installation, `grn:<org>/iam/installation/codehub` (ADR-0192), under
the grammar
[ADR-0142](./adr/0142-a-grn-names-its-organization-its-service-and-a-path-of-type-and-id-pairs-with-a-locator-the-service-reads.md).
The repositories it stores are `grn:<org>/codehub/repo/<id>`. It
reaches the policy service as a direct caller owning a `Codehub`
namespace
([ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)).

Where codehub runs is the platform's configuration,
`GARAM_APP_DEPLOYMENTS`: its server URL and the audience of its tokens,
read through each organization's installation
([ADR-0207](./adr/0207-where-an-app-runs-is-the-platforms-configuration-read-through-each-installation.md),
[apps.md](./apps.md) §Current decisions). A bot obtains a token of that
audience by the exchange of §A declared bot's token.

Built, as §A platform app's principal states it:

- **The record.** A new organization is written with codehub's
  installation, and migration `000097` wrote it for each
  organization that existed. The organization's deletion removes them by
  cascade.
- **One deployment key for every organization**, published at codehub's
  JWKS URL or held in the service keys file under the name `codehub`, at
  most two keys, RS256 as §A platform app's principal states it. A
  deployment that configures no codehub key authenticates no codehub
  installation, and nothing else about the listener differs.
- **The exchange** answers a codehub installation's assertion, with
  `audience` `policy`, the issuer's JWT whose `sub` is the
  installation. An unconfigured key, a replayed jti and
  any other audience are refused.
- **Introspection** answers a codehub installation for the tokens issued
  for the `codehub` audience, and reads one issued for `policy` as
  inactive.
- **The policy service accepts the installation as a caller.** `Codehub`
  is a `Caller` (`policy/crates/server/src/caller.rs`), bound to the
  organization its `sub` names and writing the types whose `@caller` is
  `codehub`, `Codehub::Repo` among them
  (`policy/schema/codehub.cedarschema`); `policy/README.md` §Callers
  is authoritative for the caller list and what each may write and ask.

Unbuilt:

- **An authorization-code flow** for codehub.
- **The chart rendering the issuer's settings.**

## Programs inside our servers

**Unbuilt.** Nothing below is implemented; until it is, the policy
service knows the platform by its `platform` token and codehub proves
its deployment key (§codehub's principal), as the sections above say.
[ADR-0337](./adr/0337-programs-inside-our-servers-authenticate-each-other-by-spiffe-mutual-tls-and-callers-outside-keep-their-keys-and-short-tokens.md)
decides the target.

- **Who.** `serve api`, `serve machine`, the policy service and codehub
  as we run it beside them. Every connection between two of them is
  mutual TLS 1.3 with X.509-SVIDs; the receiver refuses a peer with no
  SVID, one that does not chain to the trust bundle, or one whose
  SPIFFE ID is not on its list, each peer named by its whole ID.
- **The ID.**
  `spiffe://<trust domain>/ns/<namespace>/sa/<service account>`, each
  program under a service account of its own; one trust domain per
  deployment, set by `GARAM_SPIFFE_TRUST_DOMAIN`
  (`POLICY_SPIFFE_TRUST_DOMAIN`), `garam.sh` in production, never an
  organization's.
- **The certificate.** cert-manager issues one per program from a CA
  `Issuer` that signs SVIDs alone, 24 hours long and renewed 8 hours
  before its end; trust-manager publishes the bundle. The program reads
  `GARAM_SPIFFE_CERT_FILE`, `GARAM_SPIFFE_KEY_FILE` and
  `GARAM_SPIFFE_BUNDLE_FILE` (the policy service's under
  `POLICY_SPIFFE_`) again when they change. The machine listener's own
  pair and the root outside callers pin are not SVIDs and stay
  ADR-0040's.
- **What rides on it.** The certificate says which program calls; a call
  that speaks for a person, a bot or an installation still carries the
  issuer's token (§The issuer), and the receiver checks both. The
  platform's own calls to the policy service carry no token. codehub
  reaches `/oauth/token` and `/oauth/introspect` as RFC 8705's
  `tls_client_auth`, the machine listener asking for a client
  certificate without requiring one, and its deployment key goes.
- **Evidence.** Such an authentication is recorded with the method
  `spiffe`, the trust domain and the SPIFFE ID (§Authentication
  evidence), the words of mvmd's node API (mvmd ADR 0125).
- **Callers outside our servers are unchanged.** A connector instance,
  a bot and a PC keep registered keys and short tokens over server TLS
  (ADR-0184, ADR-0192); garam issues no SVID to an organization and
  hands none our bundle.
