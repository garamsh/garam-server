# Clusters

What an organization records about a cluster it connected: a user's
own cluster, EKS or any conformant one, whose connector dials garam
and authenticates as that record
([ADR-0184](./adr/0184-a-connected-cluster-is-a-machine-identity-that-registers-once-with-a-one-time-token-and-a-key-it-generates.md)).
The record is an instance of the organization's installation of the
`garam-bot-connector` app, `grn:<org>/iam/instance/<id>`, and what it
authenticates with is every instance's, in `platform/internal/app`
([apps.md](./apps.md)), superseding ADR-0184 decisions 1, 2 and 9
([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)).
What garam declares for it, what it reports and its bots' tokens are
the bot domain's, `platform/internal/bot` ([bots.md](./bots.md)). The
wire between garam and the connector is
`garamsh/garam-bot-operator`'s interface
`interfaces/cluster-connection/v1alpha1/`, whose server garam owes and
serves from `platform/internal/machineapi` §ClusterConnection.

No package is a cluster's own: this document holds what is true of an
instance because it is a connected cluster, and the terms the
app system's registration, exchange and rotation hold for every
instance, first met here.

## Current decisions

- **Only an organization registers a cluster, and garam.sh offers none**
  ([ADR-0323](./adr/0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md),
  [ADR-0325](./adr/0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)).
  An organization's bots run on a cluster it registered and operates, or
  on a desktop connected to it, and a personal bot runs on its owner's
  PC alone, so no person registers a cluster or holds an instance. The
  code still holds the default cluster, which the bullets below
  describe as built, and it is off unless the deployment sets
  `GARAM_DEFAULT_CLUSTER` (the chart's `defaultCluster`, garam#2996).
  Off, `CreateOrg` writes neither its installation nor its instance,
  the browser API answers its app, installations and instances, any made
  while it was on included, as not there, so no list offers one and no
  declaration is placed on one, and the machine listener answers the
  default cluster's two routes 503. Nothing is deleted.
- **No plan and no limit counted in bot run time**
  ([ADR-0326](./adr/0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)).
  garam counts no bot hours and flags no instance as metered, and the
  connector it runs keeps no plan, no cap and no `ResourceQuota`
  (#2997).

- **A connected cluster is an instance of `garam-bot-connector`,
  `grn:<org>/iam/instance/<id>`, in one organization** (ADR-0192
  decisions 1 and 11). garam mints the identifier, sixteen hex digits
  from a cryptographically secure source, because the connector learns
  its identity at registration and is configured with none before it.
  The organization installs the app once, and each cluster is an
  instance of that installation, which `garam-bot-connector`'s
  `instances` setting of `many` admits. The record, its routes, the
  actions they are decided on and the roles that hold them are
  [apps.md](./apps.md)'s, and every instance's registration, exchange,
  rotation and revocation are what the bullets below describe for a
  cluster.
- **Every cluster garam reaches is such a record**, the one garam's
  own deployment runs on included, and garam issues no PEM for a
  cluster
  ([ADR-0185](./adr/0185-every-cluster-garam-reaches-aurora-included-connects-by-the-connector-and-its-one-time-token.md)).
- **A registration token is answered once, and stored only as a
  hash** (ADR-0184 decision 3). It is 256 bits from a cryptographically
  secure source behind `garam_crt_`, answered by `createInstance` and
  by `reissueInstanceRegistrationToken`, under `Cache-Control:
  no-store`. A record holds one at a time: minting another replaces
  it. It is refused an hour after it was minted (REG-5), and it is
  spent when it is presented, however the registration fares (REG-3):
  the store deletes its row before the key is read. An expired hash
  is deleted on the next mint or spend of any instance's token, so with
  no traffic one lingers, granting nothing. A record deleted between
  the spend and the bind is refused as an unknown token is. The answer
  carries `connection`, where the connector reaches garam:
  `GARAM_MACHINE_ISSUER` as the machine listener's URL and origin, and
  the root `GARAM_MACHINE_SERVER_ROOT_FILE` names, read by `serve api`
  at start and absent where the root file is unset (garam#2996).
- **Registration is throttled per source address before the token is
  read** (REG-8): `GARAM_INSTANCE_REGISTRATION_LIMIT` a minute, ten
  unless set, past which a request is answered 429 and spends
  nothing. The binary refuses `0`, so no deployment runs without the
  bound, and a conformance run raises it
  (`deploy/charts/garam/README.md` is authoritative for the value).
  A listener with no token endpoint configured serves no
  registration, since it would have no `tokenUrl` to answer.
- **`tokenUrl` is the one a caller outside the cluster reaches**
  ([ADR-0214](./adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)): `<GARAM_MACHINE_ISSUER>/oauth/token` where
  the issuer's host differs from the configured token URL's, and the
  configured URL otherwise. The exchange and a rotation are accepted
  under either name.
- **A registration binds the public half of an RSA key of 3072 to 4096
  bits** (REG-1, REG-2). REG-1 sets the floor, and the cap is garam's,
  the operator's key bound (`operator.MaxKeyBits`). A JWK naming a
  private member (`d`, `p`, `q`, `dp`, `dq`, `qi`, `oth`), another
  algorithm or another use is refused. The key becomes the record's
  only live key: every key held before is withdrawn, with its tokens
  (REG-6).
- **The connector's assertion is exchanged on `/oauth/token`**, under
  the operator's `private_key_jwt` profile, verified against the
  record's live keys (AUTH-1). The exchange picks the instance's
  profile by `client_id`'s GRN type, and an instance's token names no
  audience.
  A token is `garam_ct_` and 256 bits, valid for an hour, stored only
  as a hash, and read on every request joined to the record and the
  key it was exchanged under, so a deleted record or a withdrawn key
  refuses it on the next request (AUTH-2). The listener's token
  resolution is `platform/internal/cli/machine_token.go`
  §identityTokens.
- **A cluster's token reaches the cluster-connection routes alone**
  (AUTH-4): `machineapi.ConfineApps` refuses an instance's token on
  every route of garam's `api/machine.yaml` its app's machine
  operations do not list, and garam-bot-connector lists none of them.
  The declarations and reports routes refuse with 401 a token of an
  instance whose app does not list them, and any other caller's; the
  registration and the rotation are the app system's own, which every
  instance reaches. The bot-token mint AUTH-4 also names is the bot
  domain's exchange ([bots.md](./bots.md)).
- **A rotation needs the current key's authorization and the
  successor's proof** (ROT-1, ROT-2), verified before the store is
  asked, so the bearer token alone rotates nothing. Each cluster's
  rotations are bounded, ten a minute, before any signature is
  verified, and past it answered 429 `throttled`. A listener whose
  token URL does not end in `/oauth/token` serves no rotation, and
  answers it 503 rather than `invalid_proof`. Both JWSs' jtis
  are spent in the transaction that adds the key. The predecessor
  retires 24 hours after the rotation, and both are live until then
  (ROT-3). A record holds two live keys at most: a third is refused
  409 `too_many_keys`. A rotation to a key a rotation made live, while
  it is live, is answered as the first was, from the key it succeeded,
  which the key's row names. A rotation to any other key the record
  has held is refused 400 `invalid_request`, the key registration
  bound included (ROT-4).
- **An organization withdraws a key, re-registers or deletes the
  record**, and each takes effect on the connector's next request
  (ADR-0184 decision 7): `revokeInstanceKey` withdraws one key and its
  tokens, a registration withdraws every key held before, and deleting
  the record, or the installation it is an instance of, cascades to its
  keys and tokens, and to what the bot domain keeps for it
  ([bots.md](./bots.md)). `listInstanceKeys` answers each key held,
  with its state.
- **`lastContactAt` is the time a record's token last resolved**, to
  within a second (ADR-0188 decision 4). The query that resolves an
  instance's token, in `platform/internal/app/postgres`, records it in
  `instance_contacts` and skips the write while the kept time is under
  a second old, so a busy record writes once a second.
- **The wire is the interface's own specification, read in place**
  ([ADR-0186](./adr/0186-the-cluster-connection-routes-are-served-from-the-interfaces-own-specification-vendored-at-a-pinned-commit.md),
  superseded in part by ADR-0196).
  `bot/api/cluster-connection/v1alpha1/openapi.yaml` is authoritative
  for the shapes, and `README.md` beside it for the behaviour;
  `make -C platform gen` generates the routes from that file, and no
  copy, pin or `check-vendor` remains. garam serves every route the
  interface defines.
- **A connector is told apart by the address it connects from and by
  its subject**
  ([ADR-0200](./adr/0200-the-machine-listener-reads-a-clients-address-from-a-proxy-protocol-header-only-from-configured-proxies-and-labels-an-exchange-by-the-subject-it-issued-to.md)).
  The per-address bounds read the TCP peer, or, from a peer listed in
  `GARAM_MACHINE_TRUSTED_PROXIES`, the source address of the PROXY
  protocol header it opens each connection with; no forwarded HTTP
  header is read. `garam_machine_token_exchanges_total` carries
  `client_id`, the subject a token was issued to, and an instance's
  exchange reads apart from an operator's by it.
- **Decided, not built: the interface and the connector move here**
  ([ADR-0196](./adr/0196-garams-connectors-are-the-module-connector-tagged-and-released-on-their-own-and-interface-4-is-garams-lib-cluster-connection.md),
  #2133). Interface 4 becomes garam's library
  `lib/cluster-connection/`, authoritative for the wire and the
  behaviour, and the vendored copy, its pin and `check-vendor` go.
  The connector is garam's module `connector/`, released on its own
  `connector/v*` tags, and garam-bot ships none.
- **Built in part, decided in the rest: every organization has a
  default-cluster instance, served by one connector garam runs**
  ([ADR-0246](./adr/0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md), #2502). A platform app,
  `garam-default-cluster`, is installed automatically in every
  organization with the fixed policy `iam:bot.host`, and its one
  instance; both are written with the organization and by
  migration 000106 for those that existed, and the system `permit`
  `installation-bot-host` lets the installation host bots on itself
  (#2711, built). The organization lists it (`defaultCluster: true` on the
  instance), places and tombstones declarations on it, and gets 403 on
  updating, deleting, re-registering or issuing or revoking keys of it
  and on withdrawing its installation's hosting, as `DELETE` of the
  installation is refused (#2722, built); a `forbid` of `iam:bot.host`
  stays its one way to stop the cluster. The operator the
  deployment registers as the default cluster's (`garam default-cluster
  operator <operator-grn>`, one record, #2712 built) lists those
  instances in pages (`GET /default-cluster/instances`, after a GRN
  cursor) and obtains a registration token for each (`POST
  /default-cluster/instances/{instance}/registration-token`) on the
  machine API, and one connector registers a key per instance. Any
  other caller, an organization's own operator and a person among them,
  gets 403, and an instance that is not a default one 404. garam
  decides this by comparing the caller with that record, not by a
  policy permit, because tenant isolation forbids a decision across
  organizations and an action an Operator may hold is one an
  organization delegates; no organization role holds it. Each token,
  and each refused request for one, is a credential event in the audit
  of the instance's organization; the list hands out GRNs only and is
  not one. The connector, `connector/cmd/default`, is built (#2713):
  it authenticates as that operator with the operator's own key,
  lists the instances in pages after a kept cursor, takes a
  registration token for each it holds no key for and registers one key
  of its own, and long-polls each instance's declarations after that
  instance's kept cursor and reports for it, each instance under its own
  identity and in a loop of its own, so one refused registration or one
  withdrawn key leaves the others served. Its state file holds each
  instance's key, record, cursor and outcomes (0600), a key is rotated
  every 30 days as the host connector's is, and an instance whose key
  garam withdrew is dropped. It applies each organization's declarations (#2723, built): the namespace
  `org-<organization id>` is made on the first declaration, with no quota
  and no cap (ADR-0326, #2997). A declaration naming another namespace is
  `conflict`; one the place will not carry (a pool, a workspace class of
  another provider) is `refused` with the reason, an outcome interface 4
  admits from its release 0.6.0. The
  machine of each Bot is made by the manager's Workspace controller, not by the
  connector, with the garam Machine API credential and none shared
  ([ADR-0283](./adr/0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md),
  #2759): the manager admits a Bot
  under its cap (6) and memory and queues the rest in creation order, a
  queued Bot reports interface 1's `Available` reason `Queued` with its
  position in the message, which the desktop and the console word
  (release 0.12.0, [ADR-0310](./adr/0310-a-default-cluster-bot-that-waits-for-a-machine-is-past-its-plans-cap-or-fills-its-disk-says-so-with-a-reason-of-its-own-that-the-platform-keeps-and-the-pages-word.md),
  #2743), a freed machine wakes the queue at once, and a Bot
  the machine cannot host is `Refused` with its reason and no machine; the
  egress rules are #2714's. A naru machine is stopped, its data volume taken into a
  snapshot, and it is deleted only once the snapshot is ready and made
  again from it; its disk grows only in place where the provider can,
  and a smaller disk is shown and never applied
  ([ADR-0318](./adr/0318-a-default-cluster-bot-moved-to-a-new-size-keeps-its-data-in-a-snapshot-of-its-machine-and-its-disk-only-grows-in-place.md),
  #2938). The connector claims each organization's namespace it makes for
  the manager's release, and the manager watches the Bots and claims of
  every namespace, so a namespace made after install is hosted with no
  restart
  ([ADR-0313](./adr/0313-the-default-clusters-connector-claims-each-organizations-namespace-for-the-managers-release-and-the-manager-watches-the-bots-and-claims-of-every-namespace.md),
  #2871). The cap counts the machines the manager made; machines other
  callers of the same orchestrator made are not counted yet (#2869). A
  bot, its engine and its tools run in one mvmd machine, and a
  machine's egress reaches the internet and garam alone.
  - A garam-owned Bot's machine is given its own connector credential:
    the manager makes the Bot's empty marker Secret `<bot>-machine`, a
    600 s token of the Bot's ServiceAccount bound to it, renewed after
    480 s, and writes it and the connector's trust bundle into the
    machine off its data volume, where the runtime reaches the
    connector's bot token server (interface 6) through one
    LoadBalancer open to the machines' hosts alone, and a running Bot's
    `Available` is the runtime's own where the provider reads a file
    bounded (garam-bot-operator ADR 0110, #2868). Built for a release
    with watched namespaces and the chart's connector; the
    organization mode gains it once garam's default connector serves
    interface 6 and the manager holds these rights in each
    organization namespace, and the address, its certificate name and
    the hosts' ranges are the cluster's values, unset in the chart.
- **Decided, not built: the default cluster keeps the home IP and the
  hosts clean, and holds an organization's AI key sealed**
  ([ADR-0247](./adr/0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md),
  #2502, #2595).
  - ADR-0247's plan table is superseded by ADR-0326: no plan sets
    concurrent bots, a month's run time or a machine's size. The
    cluster holds 6 machines at once with no memory overcommit; a bot
    past that waits in a queue the page shows.
  - Each machine's egress is limited by mvmd's host firewall
    (`garamsh/mvmd#1027`): mail ports 25, 465 and 587 dropped, 20 Mbit/s
    and 256 connections by default, one journal line for each finished
    connection, and a stop that garam reads from the Machine API's
    `status` event, phase `stopped` with `status.stopReason`
    `egress-limit` (mvmd MA-64; `machine.stopped` is orch's operator log
    alone), and tells the administrators (#2727).
    `garamsh/aurora#1104` is the backstop on the hosts' NICs.
  - The `egress-limit` stop is read and kept at the cluster: the
    naru Machine provider reports a Machine its host stopped as a
    workspace `stopped` with reason `egress-limit`, warns the cluster's
    operator once, and interface 7's acquire no longer starts it again
    (garam-bot ADR 0090, #2742). The bot then reports interface 1's
    `Available` reason `EgressLimit`, the platform keeps an
    `egress-limit` notice naming the bot once for each such stop, and the
    desktop tells the organization's owners and administrators of each
    stop after the last it told, also one that came while the app was
    closed, and words it on the usage and bot pages in English and
    Korean (#2902). A start on an administrator's word is
    #2936. The cluster cap's
    queue is built (ADR-0283) and reported as `Queued` (ADR-0310). No
    plan caps an organization's concurrent bots (ADR-0326, #2997). A bot
    that fills its disk is stopped by the manager,
    which measures each running Machine's data volume with the runtime's
    `garam-bot disk`, and reports `DiskFull`; the platform keeps a
    `disk-full` notice naming it, and the desktop and console word it
    (ADR-0310, #2747). Its start on an administrator's word waits on
    #2936's carrier.
  - The mvmd hosts are Proxmox VMs that run none of our services.
  - An organization's secrets are sealed by garam with the cluster
    gateway's public key (HPKE, from the gateway-keys route of the
    Machine API) and sent through mvmd's secrets API; garam can never
    open them. A bot uses them by three paths: a model API key through
    the LLM
    gateway inside `mvm-egress` (the engine's base URL is
    `http://<machine gateway>:8090/llm/<binding>/`, its key a
    per-Machine placeholder, with an `llm` field of `{provider,
    allowedModels, limits}` on the sealed secret and the events
    `machine.llm-usage` and `machine.llm-limit`, `garamsh/mvmd#1029`);
    an HTTP secret by egress substitution to its allowed addresses; and
    a secret that is not HTTP inside the bot, shown as not protected,
    whose way to the machine is an interface mvmd has not specified.
    Model use is only shown to the organization and is never counted
    against a limit. An organization's model keys are registered on
    its own cluster, never here
    ([garam ADR-0341](https://github.com/garamsh/garam/blob/4fdba72d8a1c2ee629bf6948d414949c9785b708/docs/architecture/adr/0341-an-organizations-model-routes-and-keys-are-registered-on-its-cluster-and-garam-knows-each-route-by-name-and-state-and-seals-no-key.md),
    #2715, which supersedes the model-key path of
    [ADR-0307](./adr/0307-the-platform-seals-an-organizations-model-key-for-a-garam-run-clusters-gateway-and-the-default-cluster-connector-binds-each-bot-to-its-own-organizations-key.md)
    and [ADR-0312](./adr/0312-the-default-cluster-manager-binds-a-bots-machine-to-its-organizations-model-key-under-a-token-it-draws-for-that-machine-and-leaves-the-gateway-address-to-the-runtime-inside.md)):
    each is an mvmd `EgressRoute` whose key is a `Secret` of the
    gateway's namespace, and the cluster's connector reports each route
    by name, hosts, model API and state in the instance's report
    (cluster-connection REP-15), never its key. garam keeps the routes
    with the latest report, answers them in `getInstanceReport`, and
    lists the model routes of every instance of an organization in
    `GET /v1/orgs/{org}/model-routes` (`listModelRoutes`,
    `iam:org.read`, `platform/internal/api/model_route.go`). A Bot
    names its routes in `agent.accounts`; placing one, with
    `agent.auth: apiKey`, that names a route the latest report of its
    instance does not carry as a model route, whose model API is not its
    harness's, or that does not allow its model, is refused 400, and
    making one that names none where that report carries no route its
    harness calls is refused 409 `no_model_route`
    (`platform/internal/bot/route.go`). Another organization's routes
    are never in the report, so they are never named. The Settings
    screen lists the routes and why one cannot be used, and the
    declare-a-bot screen offers the chosen cluster's routes by name;
    neither takes a key. Migration 000158 drops `model_keys` and the
    sealed values in it. On a PC, the desktop reads the gateway's usage
    events from the Machine API's event log and shows each bot's usage
    on the Secrets screen
    ([ADR-0304](./adr/0304-the-desktop-reads-the-llm-gateways-usage-and-limit-events-from-mvmds-event-log-and-shows-each-bots-model-usage-of-a-model-key-as-information.md)).
- **An organization's app connections are kept here, sealed**
  ([garam ADR-0342](https://github.com/garamsh/garam/blob/127376bb8a5157fce4b3c73e11138fc3b36d5778/docs/architecture/adr/0342-garam-server-keeps-an-organizations-app-connection-tokens-sealed-and-renews-them-in-one-place-and-a-gateway-gets-only-a-short-access-token-for-an-allowed-bot.md),
  garam#3120). `platform/internal/connection` keeps an app the
  organization signed in to by OAuth from a provider `serve api` reads
  from `GARAM_CONNECTION_PROVIDERS_FILE` (the chart's `api.connections`):
  `startConnection` answers the provider's authorization URL, by the
  deployment's client or one registered for the connection by RFC 7591,
  with PKCE `S256` and a state held ten minutes in `connection_flows` as
  its SHA-256, for the person who started it; `/v1/connections/callback`
  spends it, checks `iam:org.update` again, exchanges the code and
  redirects to the console's connections. The access and refresh
  tokens, a registered client's secret and a flow's verifier are sealed
  with `internal/ca`'s AES-256-GCM `Sealer` under
  `GARAM_CONNECTION_KEY_FILE`, bound to the organization, the connection
  and the column, in `connections` (migration 000157); none is answered
  or logged. An access token lapsing within a minute is renewed under
  the row's `FOR UPDATE` lock; a 400 or 401 from the token endpoint marks
  the connection `reconnect_needed`, an unreachable provider changes
  nothing. The allow list is `allow_all_bots` or the bots in
  `connection_allowed_bots`, empty for a new connection, each held by a
  `bots` row, by a live Bot declaration on one of the organization's
  records or by an active registration with the organization when it is
  set and listed while one still holds it (migration 000161 dropped the
  key to `bots`, which refused every declared bot; garam ADR-0346 adds
  the registered bot);
  connecting,
  connecting again, disconnecting (after an RFC 7009 revocation where the
  provider names an endpoint), a changed allow list and a refused renewal
  are each a row of `audit_connection_events`, which no route reads yet.
  The App connections screen of an organization's console
  (`/console/orgs/{org}/connections`, under Admin → Settings) connects,
  lists, allows and disconnects them.
- **A cluster's connector is handed a connection's access token for one
  of its workspaces**
  ([garam ADR-0344](https://github.com/garamsh/garam/blob/878f7a2d8b5945eab36c8c63c5de0c4c091a5d55/docs/architecture/adr/0344-a-clusters-connector-is-its-egress-gateways-token-broker-and-asks-garam-for-each-app-connection-token-by-interface-4-not-the-live-channel.md)).
  The connector brokers sluice's `TokenBroker/IssueToken` and asks
  `POST /cluster-connection/v1alpha1/connections/token` (CTOK-1 to
  CTOK-6), which `machineapi` §ClusterConnection serves on the machine
  listener to an instance whose app lists the route (migration 000161
  adds it to the connector and the default cluster), and which
  `connection.Service.Issue` decides from garam's records alone, in
  this order: a live declaration places the Bot on the asking record,
  the Sandbox's `principal` is that Bot's GRN (compared, never
  trusted), the record's organization holds the connection, its allow
  list names the Bot, and the token is usable or renewed. Each answer,
  issued or refused, is first a row of `audit_connection_tokens` with
  the record, the Bot, the Sandbox, the connection and the outcome, and
  never the token; an answer that cannot be recorded is not given. A
  token its provider named no expiry for is answered as lapsing in five
  minutes, so a gateway asks again. A record asks at most
  `IssuesPerCluster` times a minute and past it is answered 429 with
  no row. `serve machine` reads the connections as `serve api` does,
  from the chart's `api.connections` secret.
- **A registered bot's PC is handed a connection's access token for
  that bot's gateway**
  ([garam ADR-0346](https://github.com/garamsh/garam/blob/861a867a887819a7d54bfd00f13c171e3744b1ed/docs/architecture/adr/0346-a-pcs-desktop-is-its-egress-gateways-token-broker-and-asks-garam-for-each-app-connection-token-with-the-registered-bots-own-credential.md)).
  The desktop brokers sluice's `TokenBroker/IssueToken` on the PC and
  asks `issueRegisteredBotConnectionToken`
  (`POST /v1/orgs/{org}/registered-bots/{bot}/connections/token`) on the
  browser listener, presenting the bot's own credential, which
  `internal/api`'s `botCall` holds to the active registration the path
  names (another bot's credential is 404, a session 401).
  `connection.Service.IssueRegistered` then decides as `Issue` does from
  the connection on: the organization holds it, its allow list names the
  bot, the token is usable or renewed. Each answer is first a row of
  `audit_connection_tokens` with the bot and the connection and no
  record or Sandbox (migration 000163 lets those four columns be null
  together), and never the token. A bot asks at most `IssuesPerCluster`
  times a minute, the same limiter keyed by the bot's GRN.
- **garam's host connector holds a record of the same kind for a PC or
  mvmd-host place**, built in part
  ([ADR-0210](./adr/0210-the-host-connector-starts-the-module-connector-before-the-import-on-garam-bots-cluster-connection-release.md)).
  `connector/cmd/host` runs beside `garam-bot daemon` and takes each
  token the daemon holds for the controller `garam` from interface 12's
  registrations, claims it once, registers over interface 4 and reports
  `Registered` or `Failed`. It keeps its key and record in a 0600 file
  in its state directory, exchanges tokens and rotates the key every
  30 days. A new registration replaces the identity held once garam
  answers it; a failed one leaves it. An exchange garam refuses as a
  record whose key it withdrew (`invalid_client` with `reason`
  `client_revoked`, `machine.yaml`) clears the identity, and the
  declaration service drops the daemon's binding and that record's
  objects with it, so the desktop app offers Connect again. It stores
  which registration it
  claimed and how that ended, so after a restart it reports that one
  alone. It refuses a state directory that group or others can enter.
  It reports the place over interface 4 on a change and at least every
  60 seconds: the daemon's own objects, and the record's own alone, with
  each declaration's outcome and the orphaned ids. A daemon that stops
  answering is reported with the objects last read, each Bot's
  `Available` False with reason `NotReady`; before the daemon first
  answers, no report is sent. The daemon's activity has no member in the
  report. It is packaged as a `.deb`, an `.rpm` and an Arch package
  that nothing publishes, with a systemd service under its own account
  in the daemon's socket group; `connector/README.md` is
  authoritative for building, installing and removing them
  ([ADR-0212](./adr/0212-the-desktop-packages-recommend-the-daemons-and-the-connectors-packages-and-do-not-depend-on-them.md)).
  Its settings are `connector/config.go`'s, which is authoritative for
  their names and what each accepts.
- **The host connector carries the record's declarations into the
  daemon**, in `connector/internal/declaration`. It long-polls interface
  4's declarations and writes each as the daemon's object, owned by
  `garam` under interface 12's marker; a tombstone deletes the object.
  It keeps no cursor, so a restart reads the full set again and writes
  each declared Bot again, and an object that set no longer names is
  held back as orphaned, not deleted, until garam sends its tombstone.
  Once it is registered it keeps the daemon's `garam` controller
  binding, before it writes any object and whether or not a Bot is
  declared, without which the daemon admits none of them; a record
  whose key garam withdrew takes the binding and the objects the
  connector wrote with it, so the desktop app offers Connect again.
- **A new registration as the same record reads the full set again. As
  another record, the connector forgets the old one's declarations and
  leaves its objects in the daemon**, logging one warning for each
  object. A person removes one with
  `DELETE /daemon/v1alpha1/objects/<kind>/<name>?owner=garam` on the
  daemon's socket.
- **The host connector serves bot tokens to the daemon's host**, in
  `connector/internal/bottoken`
  ([ADR-0213](./adr/0213-the-host-connector-serves-bot-tokens-on-one-loopback-address-under-a-root-it-makes-per-start-for-the-audience-garam-connector.md)):
  garam-bot's interface 6 over TLS 1.3 on a loopback address, under a
  root made at each start, which the `garam` binding carries. For a Bot
  it applied that `garam` owns, that is not stopped and that was not
  written or made again since, it exchanges the client's proof and its
  own token for the bot's DPoP-bound token (ADR-0189, ADR-0191) and
  keeps neither. At garam-bot
  `a94ae92bd324421254cc5000705d02dc2f64cced` the daemon's host child
  does not yet ask it for one.
- **The live channel is held by `serve machine` and reached through
  its relay**
  ([ADR-0347](./adr/0347-serve-machine-holds-each-clusters-live-channel-serve-api-reaches-it-over-spiffe-mutual-tls-and-serves-a-bot-workspaces-port-preview-on-its-own-host.md)).
  A connector's channel (cluster-connection v1alpha2, garam root
  ADR-0338) is accepted on the machine listener, one per record per
  replica, and the replica is recorded as its holder in
  `live_channels`. `serve api` sends a bot workspace's port calls
  (garam root ADR-0343) to the holder's relay over HTTP/2 under SPIFFE
  mutual TLS (ADR-0337), and answers 503 `bot_not_connected` where no
  replica holds the bot's record. A port preview is served on its own
  host, with a session of one hour started by a one-time code and
  rechecked against `iam:bot.read` each minute. Both are off unless the
  relay and SPIFFE settings are set. The Ports tab of an organization
  bot's page in the console (`/console/orgs/{org}/agents/{agent}`)
  lists a workspace's open ports, opens and closes one, and opens a
  preview in a new tab from the one-time address. Its Screen tab
  appears where the bot's `display` plugin is applied in a workspace
  and the bot is running: the screen is the plugin's (mvmd ADR 0122),
  and the tab only draws it, with noVNC over the preview address of
  the plugin's websockify port 6080 (garamsh/mvmd#1100), so who may
  watch is the preview's own `iam:bot.read`. It opens to watch, and
  Operate lets the keyboard and mouse in. The runtime and the
  workspace provider carry no screen feature.

## Rationale

- Why a cluster is its own machine identity and not an operator, and
  why its key never leaves the cluster: ADR-0184. Why aurora's cluster
  takes the same path: the owner's direction recorded in ADR-0185.
- Why the token is spent before the key is read, and the throttle
  answers before the token is: a token presented is its one attempt,
  and a 429 that spent one would cost the connector its registration
  for a limit it could not see (REG-3, REG-8).
- Why the wire is vendored rather than restated in
  garam's `api/machine.yaml`: a second copy of the interface's contract
  would drift from the one its conformance suite tests (ADR-0186).
  Why it is to stop being vendored: garam-bot must not know garam, so
  the interface whose only server is garam is held where that server
  is (ADR-0196, garam-bot ADR 0051).
- Why `lastContactAt` is written at most once a second: ADR-0188.
- Why the record is an app's instance: ADR-0192 §Context.

## Open questions

- Which record kind a PC or mvmd-host place is, beyond the instance
  interface 4 registers today, waits for the interface's place version
  (garam#2084).
- Not yet built, each its own issue: the server conformance suite in
  CI (#2047), which waits for garam-bot-operator#439 to build it. The
  fixture the suite will run, `platform/tests/clusterfixture` (its
  `README.md` is the contract), carries every subcommand the suite
  names.
- A rotation from a key already retiring answers that key's earlier
  deadline, which can be under ROT-3's 24 hours; the interface's
  answer for that case is garam-bot-operator#451's.
