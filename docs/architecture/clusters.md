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
  An organization's bots run on a cluster it registered and operates,
  and a personal bot runs on its owner's PC alone, so no person
  registers a cluster or holds an instance. The
  default cluster is removed ([ADR-0350](./adr/0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md): the code, `GARAM_DEFAULT_CLUSTER`,
  the chart's `defaultCluster` and, by migration 000165, what it wrote).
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
- **The platform ships no default cluster** ([ADR-0350](./adr/0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md)). Interface 4 is
  garam-bot's again and the connector of a cluster is garam-bot's,
  `bot/operator/cmd/connector`; the app, its installations, instances
  and operator are deleted by migration 000165, and the two machine
  routes that served them (`listDefaultClusterInstances`,
  `issueDefaultClusterRegistrationToken`) and `defaultCluster` on an
  instance and a chat bot are gone.
- **Retired with the default cluster, kept as the history of what it
  decided: the cluster keeps the home IP and the hosts clean, and holds
  an organization's AI key sealed** ([ADR-0350](./adr/0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md) removes the cluster; what
  the paragraphs below say of model routes stands as ADR-0341 has it)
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
    are never in the report, so they are never named. The report also
    says which engines the connector's place runs (`engines`,
    cluster-connection REP-18), kept with the latest report. From it
    each listed route says what of it each engine runs, and each
    declared Bot says whether it takes applied skills
    (`skillSupport`, `platform/internal/bot/engine_support.go`, garam
    ADR-0526). A report without `engines` says neither. The Settings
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
  from `GARAM_CONNECTION_PROVIDERS_FILE` (the chart's `api.connections`);
  a deployment without that file offers no app and lists no connection,
  and answers a change unavailable. Calls asked while it had the file
  stay: the Inbox lists their rows without what was asked and none
  waits for a press, a chat has no card of them, an ask and a bot's call
  answer unavailable, a bot is listed no tool, and the sweep still ends
  what stood too long. A deployment is given that file only
  once the console has the screen that gives a bot a connection: a bot
  added to a list has none until somebody gives it one (below).
  `startConnection` answers the provider's authorization URL, by the
  deployment's client or one registered for the connection by RFC 7591,
  with PKCE `S256` and a state held ten minutes in `connection_flows` as
  its SHA-256, for the person who started it; `/v1/connections/callback`
  spends it, checks `iam:connection.manage` again, exchanges the code, checks
  once more as it keeps the connection
  ([organizations.md](./organizations.md) "Such a change is held") and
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
  connecting again, disconnecting (which asks for an RFC 7009 revocation
  after, where the provider names an endpoint), a changed allow list and a
  refused renewal are each a row of `org_changes`, which no route reads yet.
  The Services group of an organization's Connectors screen
  (`/console/orgs/{org}/connectors`, under Admin → Running) connects,
  lists, allows and disconnects them
  ([ADR-0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md)).
- **garam's own Slack app is one such connection**
  ([ADR-0478](./adr/0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)).
  A provider's entry is it by `slackApp`: the app's ID and the files of
  one signing secret, or of two while one takes the other's place. Such
  an entry has neither hosts nor an MCP server, so its token goes to no
  gateway, and the file's `redirectUrl` ends in
  `/v1/connections/callback`, since garam's other address for Slack is
  told from it. `platform/internal/slackapp` owns what is Slack's:
  - **A workspace is of one connection, and an organization has one**
    (`slack_workspaces`, which goes with its connection). A second
    organization's installation, another workspace under the same name
    and one over a whole Slack Enterprise organization are refused, and a
    token is revoked only where no connection is of its workspace. Once a
    connection is kept, garam asks Slack by `auth.test` whether its token
    is good still, and ends one whose app was removed meanwhile. An app
    that rotates its tokens is refused.
  - **`POST /slack/events`**, on the api's listener beside the contract's
    routes, takes what Slack signed in the last five minutes, and
    answers 401 to anything else and 503 to what the database did not
    keep within a second. `app_uninstalled` and a revoked token of the
    app's own end the connection, and a person's ends their link; the
    event's ID is kept for a day, and one of before the installation
    changes nothing. `sortMessage` says of a message whether a linked
    member, somebody else or nobody calls the app, and each is counted
    (`garam_slack_events_total`). A call starts no bot yet.
  - **A member links their own account** on the console's
    `/console/slack-link`, which opens Slack's own sign-in with
    `startSlackLink`. That takes a browser's session alone. The state and
    the nonce are kept as digests in `slack_link_tries`, for ten minutes
    and that session, and `GET /v1/slack/link/callback` spends them,
    verifies Slack's ID token and holds its workspace to the
    organization's. `slack_people` keeps Slack's ID of the person and the
    member, and no token. The member, their leaving and their suspension
    end it. Its name is read from Slack as it is shown, and what Slack
    answered is taken for a minute, in `slack_people` for every replica.
  - **A bot posts by two tools of the connection**, `list_channels`, a
    read, and `post_message` (`slackapp/post`), which the one function of
    calls runs by the bot's value. Each names a channel by an ID of
    garam's own. A channel the bot was not given is refused before Slack
    is asked. What it writes is sent as letters, so it mentions nobody,
    under the bot's name and its picture, and a channel takes one post a
    second over every replica (`slack_channels.next_post_at`). A channel
    that is shared with another company now, and was not as it was given,
    has every post wait for a press, and so has one Slack says nothing of.
    A registered bot posts to a private channel only while its owner is in
    it. What Slack said of either is taken for a minute, and what it did
    not answer is not asked again for ten seconds. All of it is looked at
    once more, with the bot's switch, when a post's turn came, and a post
    that would have less than five seconds left for its answer is not sent.
  - **A private channel's name is told to who is in it alone**
    (`slackapp.Channels.Labels`, the one way a name leaves garam): the
    bot's calls, the asks and the Inbox say "a private channel" to
    everybody else, and no row, log line or record holds the name.
  - **`GET /slack/pictures/{picture}`**, on the api's listener beside the
    events, draws a bot's picture at an address of 128 random bits
    (`slack_pictures`), which says neither whose the bot is nor which.
  - **Who may configure a bot gives it a channel** (`listSlackChannels`,
    `giveBotSlackChannel`, `takeBotSlackChannel`), which Slack is asked
    about then: one the app is not in, a private one their own account is
    not in and one Slack does not answer for are not there, and one that
    is shared with another company is refused. Anybody who may configure
    the bot takes it out again. The bot has to have the connection. A
    channel is a row (`slack_channels`) from the time it is first listed,
    which gives it garam's ID, and a bot in it is one
    (`slack_channel_bots`). Which of them answers a call that names none
    (`setSlackChannelUnnamed`) is the one of a channel with one, and the
    first as there come to be two. `org_changes` has each change by the
    bot and garam's ID of the channel.
  - **What a linked member writes to a bot is kept sealed for three days at
    most** (`slackapp.WordStore`), in a channel a bot was given and nowhere
    else. `callee` says which bot is called: the one named after the
    mention, else the thread's last, else the channel's. A call writes
    `slack_calls`, which is kept for 90 days and has no word, and
    `slack_words`; what linked members answer in that thread is kept
    beside it, and what anybody else does is a number
    (`slack_threads.not_given`). Each message has the time it goes from
    the start. A sweep each minute deletes what is over, and what runs
    read a day after the last of them ended, unless an ask of one waits. A
    message deleted or changed in Slack goes at once, and is not kept when
    Slack tells of it again (`slack_words_gone`).
  - **A bot's conversation goes with the first of the words it was given**,
    whatever deletes them (`slack_words_given` and its trigger): its name
    is among those the bot's process is told to forget, the run in it is
    told to stop, and an ask of it ends.
  - **A linked member's call starts a bot on a cluster**, as given work of
    that member (`slackapp/call/postgres.Work`, which `givenwork` finds by
    the same poll). It is a row of the kind `slack` in the bot's Inbox,
    written in the event's transaction, and a run of its own of the kind
    `slack`, whose one asker is who called. Two calls are never one run. A
    thread is one conversation of the bot with one caller. An event that
    does not say itself whose workspace it is of, or whether the channel
    is shared, starts nothing ([ADR-0483](./adr/0483-a-members-call-from-slack-starts-a-bot-before-a-real-workspace-has-answered-and-one-whose-event-leaves-out-who-it-is-of-starts-nothing.md)).
    The call goes to a process alone that says in its poll that it takes
    `slack`, by which it says that it deletes what it is told to forget.
  - **The turn holds no word of the call.** The run is given the words as it
    begins, and reads them by `listBotInbox` with the token that names it
    (`internal/api/slack_call.go`). Who called reads the same there and, of
    the run, which channel it was. Who answers for the bot is told that
    there was a call, and when. People and channels in a text are named as
    the reader may see them (`slackapp.Channels.Readable`).
  - **The bot's last words are posted in the thread by the one function of
    calls**, with the run as the request (`slackcall.Answers`), so a run
    answers once, and a bot that has to ask first asks here too. They are
    kept sealed in `slack_answers` until they are handed over, an hour at
    most. An answer to that ask begins no turn.
  - **garam writes one line under a call** (`slackcall.Lines`,
    `slack_lines`), which says how the work stands and goes once the answer
    is there. Who is not linked, or named a bot that is not there or two, is
    told so alone, once in ten minutes (`slack_notices`). These words are
    Korean and English both, as an organization says no language of its own.
  - **A run of a call keeps nothing of it**: it writes no memory and no wait
    (`bot.run_restricted`).
- **Decided, not built:** a call that starts a registered bot, which waits
  for the contract to say how a computer says that it deletes
  (garam ADR-0485 decision 12); `slack_calls` in `listAccessLog`; and the
  member's Inbox row about a link, which waits for the Inbox's rows that
  are of no task.
- **A cluster's connector is handed a connection's access token for one
  of its workspaces**
  ([garam ADR-0344](https://github.com/garamsh/garam/blob/878f7a2d8b5945eab36c8c63c5de0c4c091a5d55/docs/architecture/adr/0344-a-clusters-connector-is-its-egress-gateways-token-broker-and-asks-garam-for-each-app-connection-token-by-interface-4-not-the-live-channel.md)).
  The connector brokers sluice's `TokenBroker/IssueToken` and asks
  `POST /cluster-connection/v1alpha1/connections/token` (CTOK-1 to
  CTOK-6), which `machineapi` §ClusterConnection serves on the machine
  listener to an instance whose app lists the route (migration 000161
  adds it to the connector), and which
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
- **A connection whose service has an MCP server is called by
  garam-server, and no gateway is given its token**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md),
  for garam's ADR-0483). A provider names either `hosts` or
  `mcpServer`, which it keeps while a connection of it is there, and the
  two routes above answer for connections with `hosts` alone. The port
  `connection.Caller` lists a service's tools and makes one call, and its
  adapter dials the server's origin alone, follows no redirect, declares
  no capability of a client, and ends at a minute and 8 MiB. A call
  answers done, never run, never handed over or not known; a refused
  token is renewed once, and a call ends within two minutes.
  `connection_tools` holds each such connection's list, read as it is
  made and again when 10 minutes old, by one replica at a time, and never
  sooner than 30 seconds after a reading. A server process takes 120
  calls a minute of one bot on one connection
  (`GARAM_CONNECTION_CALL_LIMIT`). The connection keeps the account the
  service named and a number drawn from one sequence at each connecting:
  a token is read for the provider and the number decided on, and for no
  other. A tool whose schema
  the database does not take is left out of the list alone.
- **A bot holds the connections it was given**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decisions 4 and 5). The allow list says which bots may have one, and
  `connection_bots` which have it, each `allow` or `ask`; a gateway's
  token needs both. Migration 000275 gave each bot what a list gave it
  then, and a bot listed afterwards has none until a person who may
  configure it gives it one. `ask` is taken only for a connection
  garam-server calls, and a bot has a service one way at most, by a
  seat's approval too. A seat's list keeps what its bot was given, with
  each value, for the next one. A bot of a cluster that is gone keeps
  none. What is given, who answers and what is asked are changed, and
  what is asked is read, from a browser's session or an app's and not a
  CLI's. The owner of an active
  registration reads them and changes nothing by that: reading takes
  `iam:bot.configure` on the bot or that ownership, and account names
  stay with who may configure the bot or update the organization
  (`mayChange` says which the reader is). A connection a rule of the
  organization's stops is answered `unusable: blocked`, asked of the
  policy service as a call asks it. The owner of an active
  registration answers for that bot; for any other, the active member
  `bot_answerers` names.
- **One function decides each call, and one that asks is a row handed
  over once**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decisions 6 to 10). It asks in this order: the run, the request's key,
  the gift, the rules under `iam:bot.tool-call` for the connection's name
  and for `<connection>__<tool>`, whether the connection is connected,
  and the arguments' 64 KiB; before the gift, that the bot is switched
  on, which a gateway's token asks too. A provider marked `personOnly`
  is also refused, after the rules, in a run no person asked for: a chat
  turn or a task whose askers are all people, or the owner's message a
  person sent, is a person's work, and an automation's or a wait's is
  not. The list of a bot's tools and a press ask the same. The
  request's key is the bot's own, whatever the connection. One the bot
  asks first, and that is no read, is a row of `connection_calls` and an
  Inbox row of kind `request` for whoever answers for the bot, 20 of
  them open for a bot at most.
  `getConnectionCall` and `answerConnectionCall` are a person's; a press
  names the revision, the press and the digest it saw, and the call is
  decided again before it is handed over. A row is `handing` before the
  service is dialled, `unclear` once three minutes pass with no outcome,
  and nothing hands it over again but a press. An ask lapses after seven
  days, and the sealed arguments and answer are emptied 30 days after the
  call ends. A gift that goes, a connection that goes, a stopped run or
  a deleted chat turn cancels what waits and ends what failed or is
  unclear, in that write's transaction. Whoever comes to answer for the
  bot is given the Inbox rows of its open asks.
  `audit_connection_calls` keeps a row of each call
  ([audit.md](./audit.md)). `listMyInbox` lists the Inbox rows of calls
  among those of tasks: one bot's are one link, placed by its newest
  row, and counted once among what waits. Each is read as
  `getConnectionCall` reads it, so a person who answers no more is shown
  that something came and nothing of it. A row whose call waits for that
  person's press is not put away. A call asked in a chat turn is a card
  of the kind `call` under that turn's message, which `listChatCards`
  and `listMyChatCards` read from the row itself: the person of the chat
  reads that it waits and for whom, who also answers for the bot reads
  it whole, and only theirs is among one's own cards. Both lists answer
  these to a person in person alone, from a browser's session or an
  app's.
- **A bot calls what it was given, by a run's token**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decision 6). `listBotConnectionTools`, `callBotConnectionTool` and
  `readConnectionCall` take the bot's delegated token that names the
  scope `iam:bot.tool-call` and a run of the kind `chat`, `owner`,
  `given`, `automation` or `wait`; another kind is
  `bot.run_restricted`. The list is of the connections the bot was given
  and can use, without what the rules forbid, and marks no run. What a
  service answered goes out only once the run bears the outside-words
  mark ([ADR-0408](./adr/0408-a-run-is-a-row-garam-keeps-a-run-garam-began-by-itself-with-outside-words-makes-no-outward-write-and-a-cluster-run-acts-only-as-the-owner-the-cluster-confirmed.md)),
  and a call is read by the run that made it and by the run that was
  started on its answer, and what follows that one.
- **Who may configure a bot, and who answered, are told in the Inbox**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decisions 4 and 5). A row of `inbox_rows` of the kind `event`, which
  opens the bot, is written where a connection is made again with
  another account or more scopes, for each member who may configure a
  bot that has it, and where another comes to answer for a bot while an
  ask is open, for who answered before. Where a call would be asked and
  nobody answers for the bot, each member who may configure it is told
  once, until somebody answers
  ([garam ADR-0483](https://github.com/garamsh/garam/blob/67c11df3b1d31ade9d589d36edab74fc36f9a2e6/docs/architecture/adr/0483-a-bot-uses-a-connector-at-once-or-by-a-persons-press-for-the-one-call-shown-and-an-organizations-connection-is-called-by-garam-itself.md)
  decision 7). These are listed with the bot's rows of calls. Where who
  connected one leaves the organization, its owners and administrators
  are told by the same kind of row, which the database writes as the
  membership ends; it opens who left. Each is listed to a person in
  person alone.
- **A service that asks to be named** (`attribution` of its provider)
  is named where what a bot read of it may be
  ([garam ADR-0483](https://github.com/garamsh/garam/blob/67c11df3b1d31ade9d589d36edab74fc36f9a2e6/docs/architecture/adr/0483-a-bot-uses-a-connector-at-once-or-by-a-persons-press-for-the-one-call-shown-and-an-organizations-connection-is-called-by-garam-itself.md)).
  `connection.Service.ContentFrom` reads it from the record of the calls,
  which keeps each one's provider and turn: what the run, or the ones it
  went on in place of, read and was answered, and what the earlier turns
  of the same person's chat with that bot did. The answers that hold a
  bot's words carry it as `contentFrom`. The words a bot's run writes as
  a page, a task or a comment get a line naming the service at their end,
  once; an edit of a title or a property gets none. No line is added to a
  page written over its live connection, to an uploaded file or to a page
  shared with the bot from outside its organization.
- **A registered bot's computer starts what follows an answer**
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decision 10). Once the last call a run waits for is answered, the bot
  has a row of `inbox_rows` for each, of the kind `event` and about the
  `call`, listed to the bot alone. A press and its handing over write
  them, and the sweep writes the ones either missed, of runs answered
  within an hour. `beginBotRun` with those rows begins the run; a run
  told to stop gets none that starts.
- **Decided, not built: what follows an answer for a cluster's bot**
  (the same decision). No run follows an answer there, so only the run
  that asked reads the result.
- **A PC is no place, and the PC places the desktop registered are
  deleted**
  ([ADR-0349](./adr/0349-the-platform-deletes-the-pc-places-the-desktop-registered-and-keeps-every-instance-route-for-clusters.md),
  [garam ADR-0331](https://github.com/garamsh/garam/blob/4a97a4389baca4f745071efbda4887ac6f7c55ad/docs/architecture/adr/0331-a-pc-is-not-a-place-garam-places-an-organizations-bots-on-and-garam-ships-no-host-connector.md)).
  garam ships no host connector and the desktop connects no PC to an
  organization. Migration 000164 deleted every instance of kind `pc` of
  a `garam-bot-connector` installation, with its keys, tokens,
  declarations and reports, and each such installation left holding no
  instance; audit rows that name them stay. The instance routes,
  interface 4 and the upstream exchange are the clusters' and stay; the
  platform still reads no kind.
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
  rechecked against `iam:bot.read` each minute. Its writes and
  WebSocket upgrades are taken from the preview host itself,
  but for the bot's screen, whose WebSocket the console's own pages open
  ([ADR-0435](./adr/0435-a-write-a-session-cookie-authenticates-is-taken-from-its-own-origin-alone.md)). Both are off unless the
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

- **What a connector is handed is the stored declaration under the
  organization's `botInternet` setting**
  ([ADR-0431](./adr/0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md) decision 4), as
  [organizations.md](./organizations.md) §How far an organization's
  cluster bots go says.
- **Declarations are held in the shape of interface 1 release 0.18.0**
  (ADR-0431 decisions 1, 2 and 6). `000238_bot_declarations_018.up.sql`
  rewrote the ones held before, and a constraint refuses the old shape.
  Declaring, changing, starting or restarting a Bot, or setting its
  plugins, on an instance whose latest report names a release below
  0.18.0, or none, is refused 409 `cluster_update_needed`.
  A report's `WorkspaceClass` and `BotPool` objects are dropped, and
  `NotFromGaram` is a reason a Bot may report.
- **Unbuilt: the rest of ADR-0431.** A client still writes a whole
  service (decision 5), and the console has no screen for the sizes or
  for the organization's setting (decisions 2 and 3).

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

- Which record kind an mvmd-host place is, beyond the instance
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
