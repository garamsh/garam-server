# Bots

garam's bot domain: what garam declares for an app's instances to
apply, what they report back, and the tokens a connector exchanges
for the bots placed on its instance, each keyed by the instance's GRN
([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
decision 10). It is `platform/internal/bot`, which persists through
`platform/internal/bot/postgres`. The instance itself, its
registration, its keys and its last contact are the app system's
([apps.md](./apps.md)); a connected cluster is one such instance
([clusters.md](./clusters.md)). The wire between garam and the
connector is `garamsh/garam-bot-operator`'s interface
`interfaces/cluster-connection/v1alpha1/`, served from
`platform/internal/machineapi` §ClusterConnection.

| Type | Responsibility |
|------|----------------|
| `Service` | holds an instance's declarations poll until a change, a wake or the wait, keeps its report, mints a declared bot's token for its connector, resolves one presented to a route, signs a bot's service token for a deployment its declaration names, and bounds a bot's mailbox polls and acknowledgements |
| `BotTokenStore` | records a bot token for a live `Bot` declaration of the instance, under the key its connector's token rests on and bound to the key of the bot's process, and resolves a live one with that key |
| `ServiceTokenIssuer` | signs a bot's service token, unbound, naming the instance as its actor |
| `DeclaredObject` | an object DECL-7 to DECL-9 admit, kept to DECL-7's members, with the kind, namespace and name two live declarations never share |
| `Declaration` | one declaration placed on an instance: its identifier, generation and object, or none once tombstoned |
| `DeclarationStore` | places, tombstones, reads and lists an instance's declarations, and answers a page of its log after a cursor; `Declare` checks a write before it reaches the store |
| `Wakes` | the polls a process holds, by the instance or the bot they are for, which a write wakes |
| `Report` | a connector's report as garam keeps it: the members the interface names, every `spec` and `status` kept as sent and read only for a Bot's condition `Available` and `connector.contactInterval` (ADR-0197) |
| `ReportStore` | which identifiers an instance's declarations hold, and the instance's kept report, the one accepted last |
| `KeptReport` | what garam holds of an instance's reports: its latest, absent where there is none |
| `Judge` | a bot's availability on the kept report, the place's last contact and garam's clock, in REP-11's order |
| `AvailabilityStore` | the judgement kept for each bot, written only where status or reason changed |
| `AvailabilityService` | judges on each report and read and by a sweep, answers a bot's availability and holds a watcher's poll on its version |

## Current decisions

- **A personal bot runs on its owner's PC alone, and a declaration on a
  cluster is an organization's**
  ([ADR-0323](./adr/0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md),
  [ADR-0325](./adr/0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)).
  No route places a declaration for a person, and every declaration is
  on an organization's instance.
- **Built in part: every bot has one owner and acts inside what that
  owner may do**
  ([ADR-0362](./adr/0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md),
  [ADR-0368](./adr/0368-a-persons-bot-is-a-record-under-root-whose-identifier-garam-draws-one-bot-is-switched-off-by-who-may-register-it-and-the-exchange-refuses-a-bot-switched-off.md)).
  A declared bot's owner is its organization, a registered bot's the
  member who registered it, and a personal bot's the person whose
  record under `root` it is: `personal_bots`, declared at
  `/v1/me/bots` under a GRN garam draws (`pb-` and 32 hex digits),
  at most 50 a person, gone with its person. Its record names the PC
  it is of, by the ID that PC drew, and what that PC signed in as,
  which is shown to the owner and decides nothing
  ([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md) decision 18,
  [garam ADR-0400](https://github.com/garamsh/garam/blob/2dd5d97b62feb80f4ebd5650936c9f2ccfaa3073/docs/architecture/adr/0400-a-personal-bots-record-answers-the-name-its-pc-signed-in-with-which-is-shown-and-decides-nothing.md)).
  A declaration may name the bot to people in `displayName`, which is
  shown in place of its name and decides nothing; an errand keeps the one
  read when it was pressed
  ([ADR-0404](./adr/0404-a-personal-bot-is-named-to-people-by-its-display-name-and-an-errand-keeps-the-name-read-when-it-was-pressed.md),
  [garam ADR-0401](https://github.com/garamsh/garam/blob/082ac962ff16986c8827012a25f0257502dc38fd/docs/architecture/adr/0401-a-personal-bots-record-holds-a-display-name-which-is-what-people-read-as-the-bots-name-and-decides-nothing.md)).
  No name of a PC bot's work is taken or answered. The rows the release
  before kept (`bot_work_names`, `bot_work_pcs`) stay for one release,
  are sealed again as a space key changes and go with the session, the
  bot and the person (migration 000227)
  ([ADR-0472](./adr/0472-the-server-takes-and-answers-no-name-of-a-pc-bots-work.md)).
  `look` names the parts the bot is drawn with, set and kept in the same
  way ([garam ADR-0403](https://github.com/garamsh/garam/blob/b412706d0890142373ec8ea2e8835b325ff1f660/docs/architecture/adr/0403-a-personal-bots-record-holds-the-look-it-is-drawn-with-as-names-of-parts-and-an-errand-keeps-it-as-picked.md)).
  `ai` is the engine and the model the bot runs on as its PC said
  them, set and removed in the same way, shown to the owner and deciding
  nothing
  ([ADR-0417](./adr/0417-a-personal-bots-record-keeps-the-engine-and-model-its-pc-declares.md)).
  The first PC that declares its name takes a record that names none,
  and a request that does not name the record's PC neither deletes it
  nor declares over it (`bot.other_pc`). A declared bot's GRN
  stays its declaration's id. One bot is switched off and on again:
  a person's own at `/v1/me/bots/{bot}/switch-off`, an organization's
  at `/v1/orgs/{org}/bots/{bot}/switch-off` under `iam:bot.register`
  on it, kept in `bot_switch_offs` (`platform/internal/botrecord`).
  The exchange refuses a bot switched off, and so does every other mint
  of a declared bot's token: its bot token, its service token and the
  connection token its cluster asks for
  ([ADR-0368](./adr/0368-a-persons-bot-is-a-record-under-root-whose-identifier-garam-draws-one-bot-is-switched-off-by-who-may-register-it-and-the-exchange-refuses-a-bot-switched-off.md)).
  Switching it on answers the next request. garam's own routes do not
  read the switch yet, so a bot token drawn before the switch is
  accepted on them until it lapses, an hour at most. A tombstone and an
  ended registration stay final. The token and its exchange are
  [machine-identity.md](./machine-identity.md) §A bot's delegated
  token, and the decision [authz.md](./authz.md) §A decision for a bot.
- **Decided, not built: a bot manages the organization's other bots by
  switches**
  ([ADR-0392](./adr/0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md)).
  A switch is a row of `bot_manage_switches`, off where there is none,
  and goes with its bot. Making, changing, starting and stopping, giving
  to and deleting a bot, and setting its switches, are each one
  operation a person or a bot calls; a bot writes no declaration whole.
  A bot is refused itself, a bot that holds what it does not unless a
  switch of its own allows it, and anything it does not hold, read under
  the organization's one lock, which every write that gives a bot
  something takes first; what the policy service keeps is fenced by a
  count beside it. A stop is a row garam keeps and a word it writes into
  the declaration itself, so no client's write of one starts a bot. A
  declaration a bot has changed takes no write that names no generation.
  A task whose page somebody without the right has changed is held for a
  bot that manages until somebody with it confirms it. A bot made by a
  bot is the organization's, copies its maker's place and engine and
  none of its tools, and keeps `made_by`. Thirty changes an hour count
  for a line of bots. Until it is built no bot changes another.
- **Decided, not built: a bot with the right manages its organization**
  ([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)).
  A registered bot is bounded by its owner's rights. An organization's
  bot has the organization as its owner, so each request asks who asked
  it as well. It is let in when garam ADR-0450's rules are built for a
  cluster. Neither has a switch for it. After 30 changes in an hour the
  owner, or who asked an organization's bot, is asked once in the Inbox
  whether it goes on.
- **A registered bot and the chat's cluster bots say which AI runs
  each**
  ([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md) decision 11):
  the engine, the company and the model, told by the PC for a
  registered bot and read from a declared bot's declaration and its
  model route. It is shown and decides nothing. A declared bot's
  carries no time, being read as it stands. A bot record carries none,
  since no declaration is of its identifier.
- **A new bot's engine is the server's setting, written into its
  declaration**
  ([ADR-0437](./adr/0437-the-engine-a-new-bot-is-made-with-is-the-servers-setting-and-is-written-into-its-declaration.md)):
  one that names none is stored with `GARAM_DEFAULT_BOT_ENGINE`,
  `claude-code` where unset, and the model routes answer the same as
  `defaultEngine`. No bot that exists is given one.
- **No plan and no limit counted in bot run time**
  ([ADR-0326](./adr/0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)).
  garam counts no bot hours, keeps no limit and no plan, and flags no
  instance as metered (#2997, migration 000147). The notices of an
  egress stop and of a full disk stay.

- **Placing a declaration is `iam:bot.place` on the target instance**,
  held by the owner and the administrator (ADR-0192 decision 10,
  superseding ADR-0187 decision 1), and reading the declarations and
  the report is `iam:instance.read` on the installation.
  `platform/internal/org/role.go` §machineActions and
  `policy/schema/iam.cedarschema` are authoritative for the grants.
- **`iam:cluster.declare` is withdrawn without a mapping.** No action
  takes its place for a grant an organization wrote, so policy
  migration `policy/migrations/000004_cluster_declare_withdrawn.up.sql`
  deletes every stored permit any version of which names it, one
  naming other actions beside it included: a version is never
  rewritten, and deleting a permit only takes grants away. Each
  removal is recorded in the organization's audit as an
  `iam:policy.delete` the service made. A grant of it to someone
  outside the owner and the administrator lapses with it, and its
  organization writes the grant again as `iam:bot.place`. A guardrail
  naming it stays: a forbid of an action no manifest declares decides
  nothing, and deleting one naming another action beside it would
  lift that action's deny.
- **Only an instance whose installation hosts bots is a target or an
  actor** (ADR-0192 decision 10). Each declaration write asks the
  policy service `iam:bot.host` with the instance's installation as
  principal and as resource (`bot.Hosts`), past the service's cache,
  and a refusal is answered 403. The bot-token exchange asks the same
  of the actor's installation, and a refusal is answered 400
  `invalid_request`. An installation whose app does not ask to host
  bots is refused at both, whatever a permit grants. Reads, the long
  poll and the report are not gated. The owner grants it
  ([apps.md](./apps.md) §Current decisions, bot hosting).
- **A withdrawal of bot hosting stops what comes next, not what is
  placed.** It deletes the grant and then every bot token minted for
  an instance of the installation, so a token minted before it is held
  by nothing after it. The grant is the policy service's and the
  tokens this database's, so the two are not one transaction. The
  declarations already placed stay until the organization tombstones
  them: the connector goes on reading them on its long poll and
  applying them, and its reports are kept, while a write placing or
  changing one is answered 403 and an exchange for a bot's token 400
  `invalid_request`.
- **An organization places declarations on an instance, and its
  connector long-polls them**
  ([ADR-0187](./adr/0187-a-declaration-placed-on-a-cluster-is-written-under-iam-cluster-declare-into-a-log-per-record-the-connector-long-polls.md)).
  The browser routes are `listInstanceDeclarations`,
  `createInstanceDeclaration` (garam draws the identifier),
  `getInstanceDeclaration`, `putInstanceDeclaration` (a new identifier,
  or the next generation of a live one) and
  `deleteInstanceDeclaration`, which tombstones, each under the
  instance's path. garam's `api/openapi.yaml` §instance is
  authoritative for them. Each write is the next generation, and a
  tombstone is a delete at the next generation carrying the identifier
  alone. Deleting the instance, or the installation it is an instance
  of, cascades to its declarations and their log, all but the
  identifiers. Deleting the organization has each cluster delete what it
  runs first (`bot.Removal`,
  [ADR-0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
  decisions 6 and 7).
- **A declared object is refused at the write unless the connector
  would admit it**, and is stored as admitted:
  - interface 1's own parser, `manifest.Parse` of
    `github.com/garamsh/garam-bot/api` at the version `platform/go.mod`
    pins, admits it, which refuses an unknown field, an image (DECL-9)
    and a secret named other than as `<secret-name>/<key>` (DECL-8);
  - it has a namespace;
  - it is at most 64 KiB once kept;
  - DECL-7's members alone are kept, numbers as written.

  A refusal of the first two is answered 422 naming the field. 
  `bot.ParseDeclaredObject` is the check. Two live declarations of an
  instance never name one object, and the index
  `bot_declarations_live_object_idx` holds that too (created by
  `platform/migrations/000085_cluster_declarations.up.sql` and renamed
  by `000091_bot_domain.up.sql`). A declaration of a kind, namespace
  and name the instance's kept report shows held by a cluster-owned
  object is refused 409, whether it is new or a next
  generation moved onto that name. That refusal is a courtesy, read in
  the write's transaction: the connector's `conflict` is what holds
  ([ADR-0188](./adr/0188-garam-keeps-a-connected-clusters-latest-report-as-untrusted-display-data-and-its-last-contact-from-its-token.md)
  decision 6).
- **An identifier names one declaration, once, across every
  instance.** It is 1 to 128 letters, digits, `.`, `_` or `-`, and one
  garam draws is `decl-` and sixteen hex digits. A tombstoned
  declaration's identifier is refused 409, as is one placed on another
  instance, and `bot_declaration_ids` keeps each one after its
  instance and its organization are gone. It names no other bot of the
  organization either ([bot-records.md](./bot-records.md) §A bot garam
  declares).
- **Each instance keeps a log of its changes, at positions drawn while
  the write holds the instance's row**, so they commit in order. The
  long poll is `watchDeclarations` on the machine listener:
  - with no cursor it answers the full set of live declarations as
    applies, paged, then the log cursor at the position the set began
    at;
  - after a cursor it answers the changes in write order, a hundred
    to a page with `more` where more remain;
  - an empty page is held up to `wait` seconds, fifty unless asked,
    and a full set is answered at once.

  Cursors are `c.<n>` and `f.<base>.<sent>`; `bot.ParseCursor` is
  authoritative for them. Each instance's polls are bounded, 300 a
  minute, and past it answered 429 `throttled`. An instance deleted
  while a poll is held is answered 401.
- **A change is kept 30 days** (DECL-6). Each write purges its
  instance's older ones and moves the purged position to the last
  deleted, and a cursor at or before that position is answered 410
  `cursor_expired`. A full set is never purged.
- **A write wakes the polls held on its instance on every `serve
  machine` process** through Postgres, as a watch crosses processes
  ([ADR-0027](./adr/0027-a-watch-crosses-processes-through-postgres.md)).
  The write's transaction notifies `garam_bot_declarations` with the
  instance's GRN. `botpg.ListenDeclarations` holds one connection per
  process, and a held poll reads again every five seconds besides, so
  a notification lost to a reconnect costs at most that long.
- **An instance keeps its latest report, as untrusted display data**
  (ADR-0188). `report` on the machine listener answers 204, and
  keeps the report accepted last, whatever its `observedAt`
  ([ADR-0386](./adr/0386-the-report-garam-keeps-of-a-connected-cluster-is-the-one-it-accepted-last-whatever-its-observed-at.md)).
  Before it is
  kept, garam drops:
  - each outcome and object naming an identifier no declaration of
    the instance holds, live or tombstoned;
  - each garam-owned object whose marker names another instance.

  A Secret, a ConfigMap or any kind not declared is refused 400
  `invalid_request`, and a body over 4 MiB 413 `report_too_large`, the
  one body the listener bounds past its 1 MiB. Each instance's reports
  are bounded, 120 a minute. `getInstanceReport` answers the kept
  report under `iam:instance.read`, for a console to render as text,
  with the instance's last contact read from the app system. The two
  are separate reads of two stores, not one snapshot, so a report and
  a contact written between them can be answered from different
  moments; ADR-0188 makes both display data. Every `spec`, `status`
  and `message` is kept as sent, and read only as the next bullet
  says.
  `platform/migrations/000091_bot_domain.up.sql` holds the rows'
  current names.
- **A bot's availability is judged from its place's report by garam's
  clock** (ADR-0197). It reads one Bot condition, `Available`, and
  `connector.contactInterval`, and answers `Unknown` with the reason
  `PlaceUnreachable`, `ReportStale` or `NotReported` before the
  reported condition, in REP-11's order. It judges on each report, on
  each read and every 30 seconds, and keeps a row only where status or
  reason changed (`platform/migrations/000094_bot_availability.up.sql`).
  `getBotAvailability` is a long poll over that row's version, woken
  through the Postgres channel `garam_bot_availability`. A person with
  `iam:bot.read` on the organization reads it on `serve api`, and a
  bot of the organization with `iam:bot.read` on the bot it asks about
  on `serve machine` (ADR-0411).
- **A workspace the place stopped on its own runs again on a word in
  the Bot's spec.** `startBotWorkspace` (`POST
  /orgs/{org}/bots/{bot}/start`) writes the time into the Bot
  declaration's `spec.workspaceStart` as its next generation, for a
  person who reads the bot with `iam:bot.read` and may place it with
  `iam:bot.place` on its instance, and only while the bot is judged
  for a stop its place made (`EgressLimit`), or for a
  Machine its manager stopped because it filled its disk (`DiskFull`),
  which the manager starts once and stops again, saying the start was
  refused, while the disk is still full (#2941); any other judgement
  is answered 409. `Declare` keeps the `workspaceStart` a declaration
  holds when a write of the same Bot names none, so a client that
  writes the Bot whole does not undo the word. The place starts the
  workspace once, where the word is later than the stop (bot ADR 0093,
  interface 1 START-1, interface 7 WS-1); no migration holds it.
- **A person stops a cluster's bot and starts it again with two words in
  its spec** (bot ADR 0154, interface 1 PAUSE-1, garam#4104).
  `stopBotWorkspace` (`POST /orgs/{org}/bots/{bot}/stop`) writes
  `spec.workspaceStop` for one who may start the bot, and writes nothing
  where the bot is stopped already. It is asked for only on a place that
  reports interface 1 release 0.20.0 or later
  (`internal/bot/cluster_release.go`, `StopRelease`): an earlier one
  reads the word as nothing and the bot would run on, so the call is 409
  `cluster_update_needed`. The place ends the task in hand, stops the
  workspace with its files kept and reports `Paused`, which keeps no
  notice, since a person asked for it. `startBotWorkspace` ends the stop
  whatever the bot is judged: the declaration's two times decide, and
  the start is written later than the stop.
- **An organization's bot carries workspace plugins, each pinned by
  digest when it is saved** (garam-bot ADR 0098, interface 1 PLUG-1 to
  PLUG-3, garam#3002). `internal/botplugin` lists garam's defaults
  (`lib/pluginregistry`'s `defaults.json`, under the registry
  `GARAM_PLUGIN_REGISTRY_PREFIX` names, by default
  `registry.garam.sh/mica/plugins` where mica publishes them, mica ADR
  0182) and the repositories an
  organization adds (`putPluginReferences`, migration 000145), and
  reads a repository's versions from its registry through a
  five-minute cache that answers the last read, `stale`, where the
  registry cannot be reached. `Declare` and `putBotPlugins` resolve each
  `spec.plugins` tag to `<repository>@<digest>`, keep the tag as
  `version` and name the plugin by its Feature's id; a reference that is
  no built plugin is 422, a registry that cannot be read 503 with
  nothing written, and a person's instance carries no plugins.
  `restartBotWorkspaces` writes `spec.workspaceRestart` as
  `startBotWorkspace` writes its word, and `Declare` keeps it as it
  keeps `workspaceStart` and `workspaceStop`. `getBotPlugins` joins the declared plugins
  with the `status.plugins` the instance's latest report holds, display
  data. Each organization's registries are read with the credential it
  set per host (`putPluginRegistryCredential`, migration 000148),
  sealed under `GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE` and bound to
  the organization and host, through a registry client and cache of its
  own made anew when its credentials change, and anonymously where it
  set none; `listPluginRegistryCredentials` answers each host and
  whether a credential is set, never one, and a tag resolves as the
  organization of the bot's place
  ([ADR-0335](./adr/0335-an-organizations-plugin-registries-are-read-with-a-credential-it-sets-per-host-sealed-under-a-key-of-their-own-and-kept-apart-per-organization.md)).
- **A placed bot's token is minted by an RFC 8693 exchange** at the
  machine listener's token endpoint, with the connector's token as the
  actor, for a bot a live `Bot` declaration places on the actor's
  instance (#2049). ADR-0189's "garam's audience" is that endpoint's
  URL. Each instance's exchanges are bounded, and a withdrawn instance
  key takes the bot tokens minted under it, through
  `platform/migrations/000091_bot_domain.up.sql`
  §instance_key_withdrawn
  ([ADR-0189](./adr/0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)
  decision 2, [machine-identity.md](./machine-identity.md) §A declared
  bot's token, [bot-records.md](./bot-records.md) §A bot garam declares).
- **A bot's token is bound to its process's key.** The exchange's
  transport verifies the DPoP proof the bot's process signed and hands
  the domain its key's thumbprint, which `MintBotToken` refuses to be
  without and keeps as the token's `cnf.jkt`
  ([ADR-0191](./adr/0191-every-token-garam-issues-to-a-bots-process-is-bound-to-that-processs-key-by-dpop.md),
  [domains.md](./domains.md) §A token bound to its holder's key).
- **A bot's token is exchanged for an app's service token**, the one
  unbound token of a bot. The domain reads the live declaration's
  `permissions.services` against the deployment the audience names, by
  app slug and audience, with no branch for any app
  ([ADR-0209](./adr/0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md),
  [machine-identity.md](./machine-identity.md) §A declared bot's
  token).

- **A declared bot and a bot record are one resource** in this
  domain, under one identifier space and one `iam:bot.read`
  ([ADR-0203](./adr/0203-the-agent-to-bot-rename-rewrites-stored-grns-and-keeps-old-names-only-where-another-repository-reads-them.md)).

- **The console reads, and declares nothing.** An instance's page
  lists the bots declared on it, each with one state from
  `getBotAvailability` and the report's outcome for it; the connector
  program's instances have no page and their addresses lead to Bot
  clusters
  ([ADR-0405](./adr/0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md))
  ([ui-words.md](./ui-words.md) §Bot state); declaring stays the
  CLI's. These are not merged with the bot records the Bots pages
  show.
- **The stops of an organization's bots are kept for it, and nothing
  of their run time is counted** (ADR-0326, #2997). A bot whose
  `Available` condition turns `EgressLimit` (interface 1 STA-2, release
  0.11.0) is kept in `bot_usage_notices` as an `egress-limit` notice
  naming the bot, once for each change into it that is not a return
  from garam's own `Unknown` (migration 000135, #2902). A bot whose
  condition turns `DiskFull` (interface 1 STA-2, release 0.12.0),
  stopped because it filled its disk, is kept as a `disk-full` notice
  naming it the same way (migration 000138, #2747). `getBotUsage`
  answers the month's notices; the bot-token exchange counts nothing
  and stops no organization. A refusal that still names interface 4's
  removed `concurrentBotCap` (release 0.7.0, gone in 0.9.0) is a
  refusal with no reason garam acts on. Migration 000147 drops the
  counted hours, the limits and the `metered` flag.
  ([ADR-0326](./adr/0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)).

- **An org bot's model usage is kept as its cluster's connector
  reports it, as information** ([ADR-0341](./adr/0341-garam-keeps-each-model-usage-event-a-clusters-connector-reports-once-for-a-bot-placed-on-it-and-shows-the-months-totals-as-information.md), garam#3103).
  Each event a report's `usage` carries (cluster-connection REP-14) is
  kept once by instance, source and id in `bot_model_usage` (migration
  000154), only for a `Bot` declaration placed on the reporting
  instance, apart from the report. `getBotModelUsage` answers the
  month's totals per bot, route and model; a limit reached is the
  organization's `bot_model_limit` event; the bot's page shows the
  usage in the desktop's words (ADR-0304). Nothing garam decides reads
  the counts.

- **A bot works in Cowork through fifteen hub tools**, a bot of the
  owner's in the personal Cowork on its PC as a participant, a bot
  registered with an organization in that organization's Cowork as
  itself, with its own credential
  ([ADR-0295](./adr/0295-a-bot-finds-acts-wakes-and-remembers-in-cowork-through-typed-tools.md)):

  | Kind | Tool | What it does |
  |------|------|--------------|
  | Find | `find_in_cowork` | searches under a drawer, or lists what it holds, as markdown links |
  | Find | `read_node` | reads a node as markdown with its properties, links, backlinks and a drawer's nodes; `follow` adds the first linked and linking bodies |
  | Act | `create_page` | makes a page |
  | Act | `edit_node` | changes any node's body, merged over the version read, and properties |
  | Act | `schedule_meeting` | makes a schedule node with its start, end and attendees; without a start, a date field with a time of day is its start |
  | Act | `add_todo` | makes a to-do with its assignee and due day, the one it is assigned to answering by default |
  | Act | `assign_todo` | sets a to-do's assignee and person field, `me` for the bot |
  | Act | `finish_todo` | sets its status done and ticks its checkbox field, picks its select field's done option, or ticks its checklist |
  | Act | `write_meeting_notes` | adds to a meeting's `## Notes` |
  | Act | `post_in_room` | adds a line mentioning the bot to a chat room |
  | Memory | `recall` | searches or lists the bot's own memory drawer |
  | Memory | `read_memory` | reads one of its nodes |
  | Memory | `remember` | keeps a page or a drawer there |
  | Memory | `revise_memory` | rewrites one |
  | Memory | `forget` | deletes one for good |

  On the platform the Cowork's list, read, create, change, search and
  tree routes take the registered bot's credential under its worker
  role link, which holds `document.read` and `document.write`
  ([ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)). `listCoworkBacklinks` answers the nodes that link a
  node, and the memory routes (`listCoworkMemory`, `rememberCowork`,
  `getCoworkMemory`, `changeCoworkMemory`, `forgetCoworkMemory`) reach
  `.memory/<bot slug>`, written by the bot alone and read by it and its
  owner, whom `bot_memory_owners` names and no policy
  ([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
  decision 10). The two also read the versions of its pages and take
  them back by the page routes. `editCoworkPage` changes
  a page by its blocks and answers `applied` or `retry`
  ([ADR-0380](./adr/0380-every-change-to-a-page-is-a-row-of-its-own-versions-gather-them-a-revert-and-a-take-back-are-new-changes-and-a-bot-edits-blocks-by-their-line-breaks-id.md)).
  A body links `[name](node:<id>)` and mentions
  `[@name](person:<GRN>)`. A write that names a bot, a task given to it
  among them, sends it no message: it reads what is its turn from
  `listBotCoworkTasks` and what mentions it from `listBotCoworkNotices`
  ([ADR-0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md)).
  Decided, not built: it reads both from `listBotInbox`, and works a task
  by `iam:task.*` and not by a page
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)).
  A meeting, a page with a time and no assignee, mails whom it names
  when it starts, from `cowork_wakes`
  swept every 30 seconds. The PC's side is
  [desktop-hub.md](./desktop-hub.md) §Connectors, automations and
  documents.
- **What the organization's bots finished and what waits is read by every
  member, and which task it is by who is in it** (garam ADR-0490).
  `listWorkBots`, `listWorkWaiting` and `listBotFinishedTasks`
  (`platform/internal/api/bot_work.go`) ask `iam:bot.read` and are of the
  bots the caller may read, those an operator runs and those declared on
  the organization's clusters (`bot.Store.ListOwn`). A registered bot is
  in none of them. Who a task's assignee is and where it stands are in
  its sealed head, so a read opens the head of each open task a bot is a
  party of, or of each it finished in 30 days, and the words of one page.
  A bot is named a task only where it is in the task itself and so is
  everyone who asked it: those of its run, and its owner. Outside a run
  they are the one person whose turns it holds, where it holds any, and
  its owner. Where there is neither, or it holds the turns of more than
  one person, it is named none. The console shows the three
  on Work and on a bot's Overview.

## Rationale

- Why placing a bot is the bot domain's act, decided on the instance,
  and only on an instance whose installation hosts bots: ADR-0192
  decision 10 and §Context. Why `iam:bot.host` lists the installation
  as its principal though no app may request it: ADR-0193.
- Why placing a declaration is an action of its own rather than
  `iam:instance.update`, why an identifier is never placed twice, and
  why the wake goes through Postgres: ADR-0187.
- Why one report per instance, and why a tombstoned declaration's
  identifier still counts as placed: ADR-0188.
- Why a report observed no later still replaces the kept one: ADR-0386.
- Why availability is read from the report and aged by garam's clock,
  and why only a person and a bot read it so far: ADR-0197.
- Why a start of a workspace the place stopped is a word in the Bot's
  spec, rather than a counter or a call of its own to the connector:
  bot ADR 0093.
- Why a bot is a principal of its own and its token is exchanged by
  the connector: ADR-0189.
- Why a bot reaches Cowork through typed tools over the one node API,
  why a body refers by markdown links, and why a meeting's wake is
  planned at its write: ADR-0295.

## Open questions

- garam's own routes reading a bot's switch on every request, which
  ADR-0362 decision 9 asks and ADR-0368 leaves unbuilt; and an alias
  garam draws for a declared bot, the gaps list's B1 row.

- A bot as the caller of `getBotAvailability`, which needs the `Bot`
  entity fed to the policy service as `@caller` (#2137).
- The console shows no declared object but a bot, and nothing of a
  report beyond each bot's setup outcome and the last contact.
