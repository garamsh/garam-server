# Apps

How every system that connects to garam is registered, reviewed,
installed in an organization and authenticated, and what each app's
settings decide
([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)).

**Built in part (#2081).** The core runs: `platform/internal/app`
holds the three records, persisted through
`platform/internal/app/postgres`, and an instance's registration,
exchange, rotation and revocation, which were a connected cluster's.
An install writes its `permit`s, an uninstall purges the policies
naming what it removed, and an installation exchanges an app key's
assertion for the issuer's token. `garam-bot-connector` is the one
app, seeded by `platform/migrations/000088_apps.up.sql`. The console
pages are built (`platform-web/src/app/console/orgs/[org]/connectors`,
under Admin in the sidebar, where an app is called a connector
([ADR-0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md))): the apps an organization may install,
installing with the requested actions and the scope shown first,
an installation's instances with their last contact, a registration
token shown once, key revocation, uninstalling, and the owner's grant
or withdrawal of bot hosting for an app that asks for it (#2082).
Organizations register, change and delete apps, publication and a
public app's revisions are reviewed by server commands, and an owner
sets app keys (#2083). Not yet built, and described below as decided:
the events feed, webhooks and the console pages of registration
(#2083). `codehub` is a platform app, installed
automatically in every organization with its fixed policies, seeded by
`platform/migrations/000097_platform_apps_cowork_codehub.up.sql`
([machine-identity.md](./machine-identity.md)). `garam-default-cluster`,
the platform app of ADR-0246 that migration 000106 seeded, is deleted
with its installations and instances by migration 000165
([ADR-0350](./adr/0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md)).

| Type | Responsibility |
|------|----------------|
| `App` | an app's record: every setting a path reads, among them its visibility, its instance setting and the machine operations its tokens reach |
| `Installation` | one app installed in one organization under the app's slug, with its scope and the incarnation that tells it from an earlier one |
| `Instance` | one running copy of an installation's app under an identifier garam minted, with what the organization calls it, says it is for and says it runs on |
| `Instances` | an app's instance setting, `none`, `one` or `many`, and whether an installation holding some admits one more |
| `Scope` | what an installation's grants reach: the whole organization, the zero value, or projects of it |
| `Deployment` | where an installed app runs: its server URL, the audience of its tokens and the scope a bot's service is filled with |
| `Deployments` | the configured deployments, and which of them an organization's installations register |
| `Grant` | one `permit` an install writes: its identifier under the installation's incarnation, its name and its Cedar text |
| `DetailsPatch` | a parsed name, description and kind, each absent where the caller said nothing |
| `Store` | registers, changes and deletes apps and their keys, reads the apps an organization may see, installs and uninstalls, and creates, reads, lists, changes and deletes instances |
| `Registration`, `Change` | what an organization says registering an app, or changing it |
| `Submission` | the request that waits for the platform's decision, under its review number |
| `Lifecycle` | takes away, in every organization, what an app's change or deletion ends |
| `AppKey` | a public key a registered app's owner set |
| `PublicKey` | the public half of an instance's RSA key, parsed from the JWK it sent, with its RFC 7638 thumbprint as `kid` |
| `Key` | a key the instance holds, live or withdrawn, and the row an exchange or a rotation verified with |
| `CredentialStore` | what an instance authenticates with: the hash of its registration token, its keys, the hashes of its tokens and the jtis its signed requests spent |
| `Service` | registers an instance, exchanges its assertion for a token and rotates its key |

## Current decisions

- **Three resources, under `iam`.**
  - An app, `grn:root/iam/app/<slug>` when the platform registers it
    and `grn:<org>/iam/app/<slug>` when an organization does. A slug is
    unique across every owner and never reused.
  - An installation, `grn:<org>/iam/installation/<slug>`: one app in
    one organization, at most one per pair, named by the app's slug,
    carrying its scope and an incarnation.
  - An instance, `grn:<org>/iam/instance/<id>`: one running copy,
    garam minting the identifier, its installation its Cedar parent.
    Its kind is a string garam stores and never reads.
  - "Installation" names garam's app's alone. The per-organization
    record of an external service's app garam brokers (garam-bot ADR
    0038) is an external app connection.
- **An app's record carries every difference between apps**, and no
  path branches on which app it is:
  - visibility, `private` or `public`, and its review state;
  - requested actions, as single action ids, and whether it asks to
    host bots;
  - instances, `none`, `one` or `many` per installation;
  - delivery, `pull` or `webhook`;
  - up to two public app keys;
  - whether its tokens reach the browser-facing API.

  The platform alone writes four more, which are off or empty for an
  app an organization registered: automatic installation, the machine
  operations its tokens reach, the issuer audiences it may obtain and
  whether it introspects its own, and the fixed policies written with
  each installation.
- **Registration and review.** The platform's apps,
  `garam-bot-connector` and `codehub`, are
  written by a migration and the deployment's configuration, and are
  public. An organization's owner or administrator registers, changes
  and deletes its own under `iam:app.create`, `.update` and
  `.delete`; every member reads its own and every public app under
  `iam:app.read`.
  - A registered app starts `private`, installable only in its own
    organization, and needs no review.
  - Asking for `public` makes it `pending` until a platform
    administrator approves or rejects it by a server command. A public
    app's changed requested actions, bot-hosting request or webhook URL
    is a pending revision, and every installation uses the last
    approved one until it is approved. What it drops is not part of the
    wait: it leaves the approved request at once.
  - A public app goes private only while no other organization has it
    installed. Deleting an app, by its owner or by a server command,
    deletes every installation of it.
- **Installation.**
  - The install screen lists each requested action with the
    registry's description of it, and asks for the scope: the whole
    organization or chosen projects. An install accepts the set whole
    and writes one `permit` per action on the installation, its
    resource in that scope.
  - Because it writes `permit`s, `iam:installation.create` and
    `.update` are the owner's; the administrator holds `.delete`, and
    every role `.read`.
  - Bot hosting is shown apart and unselected. Selecting it is a
    second owner write in the same flow, a `permit` of `iam:bot.host`
    on the installation itself.
  - An action an approved revision adds waits for each owner to
    accept it; one it drops is withdrawn at once.
  - An automatically installed app is written with each organization,
    over the whole of it, with its fixed policies, and only a server
    command revokes it.
  - Uninstalling deletes every policy whose principal is the
    installation or one of its instances, whoever wrote it, so a
    reinstall inherits nothing.
- **Authentication is `private_key_jwt` under `machine-token.v2`, two
  ways.**
  - An instance's key: a one-time registration token, a key the
    instance generated, one-hour tokens read on every request, rotation
    under the current key and revocation per instance, as
    [clusters.md](./clusters.md) describes for a cluster today. The
    registration limit becomes `GARAM_INSTANCE_REGISTRATION_LIMIT`.
  - An app key: an assertion naming an installation's GRN, exchanged
    for a token of that installation. A platform app's keys stay in the
    deployment's service keys file; a registered app's owner sets the
    public halves.
- **No app can widen a grant.** No app may request an action that
  grants, delegates or changes membership, roles, invitations,
  policies, consent, a principal's credentials or the organization
  itself. ADR-0192 decision 6 lists today's members, among them the
  group and project membership actions, `iam:org.invite` and its parts,
  `iam:operator.delegate`, every policy write and `iam:bot.host`.
  `app.Floor` lists them, and `app.Requestable` refuses each in an
  app's requested set whatever principals its declaration lists
  ([ADR-0193](./adr/0193-the-floor-is-held-in-an-apps-requested-set-and-not-in-the-schema-and-an-instances-last-contact-stays-the-app-systems.md)),
  so a new action of that property is unrequestable once it is added
  there.
  An instance holds what its installation holds and nothing of its
  own, and no grant crosses the organization.
- **Where a platform app runs is configuration, not a record**
  ([ADR-0207](./adr/0207-where-an-app-runs-is-the-platforms-configuration-read-through-each-installation.md)).
  `GARAM_APP_DEPLOYMENTS` on `serve api` and `serve machine` names, by
  app slug, one
  deployment's server URL and the audience of its tokens
  (`deploy/charts/garam/README.md` is authoritative for the value). A
  deployment says its level, 0, 1 or 2 and 0 where it says none, and
  a token whose owner is an organization is signed only for level 2
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)). A
  deployment is registered in an organization while the organization
  holds an installation of its app that is not revoked
  (`app.Deployments.Registered`), and no organization writes one. No
  audience is `policy` or the message issuer, and no two apps share
  one. A bot's exchange for a service token asks it
  ([ADR-0209](./adr/0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md),
  [machine-identity.md](./machine-identity.md) §A declared bot's
  token).
- **A deployment's `scope` fills a bot's service**
  ([ADR-0431](./adr/0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md) decision 5).
  It is 1 to 32 of its app's actions, and a deployment with none is no
  bot's service. A start refuses a `scope` holding an action no bot may
  ask, or one below level 2. A client names a service in a declaration
  by `name`, and the write fills `server`, `audience` and `scope` from
  the deployment of an app the organization has installed: with none it
  is 409 `service_not_installed`, and a value of the three that is
  neither garam's nor the one the declaration holds is 400. A changed
  deployment reaches a bot at its declaration's next write. The exchange
  of a cluster bot's delegated token refuses a scope outside the
  deployment's.
- **A token reaches** the app system's own machine routes, the machine
  operations its record lists and nothing else on that listener, the
  issuer's exchange and introspection as its record lists them, the
  browser-facing API only where the record says so, and the bot-token
  exchange only for an instance whose installation holds
  `iam:bot.host`. A platform app's floor is its record's fixed
  policies.
- **Delivery.** `pull` reads a per-installation event log by long
  poll, kept 30 days. `webhook` posts each event as a JWS under
  garam's issuer key, `typ` `garam-event+jwt` and `aud` the app's GRN,
  only to an address that resolves outside loopback, private,
  link-local, unique-local and metadata ranges at that attempt, with
  no redirect followed. It is retried for 24 hours and then recorded
  as failed. An app's own protocol, such as the connector's
  declarations feed, stays its own routes.
- **Actions** replace `iam:cluster.*`: `iam:app.*`,
  `iam:installation.*` and `iam:instance.register`, `.read`,
  `.update`, `.reissue` and `.delete`, each named and none granted by
  wildcard. Placing a bot on an instance is the bot domain's
  `iam:bot.place`.
- **What is built of the actions** (#2081, #2082): `iam:app.read`,
  decided on the reader's organization; `iam:installation.create`,
  `.read`, `.update` and `.delete`; `iam:app.create`, `.update` and
  `.delete`, each decided on the owning organization, since no `App`
  entity is fed to the policy service; and `iam:instance.register`,
  `.read`, `.update`, `.reissue` and `.delete`, decided on the
  installation, so a grant on one installation reaches its instances
  and no other's. Every role holds the three `.read`s, the owner alone
  `iam:installation.create` and `.update`, and the owner and the
  administrator the rest.
  `platform/internal/org/role.go` §machineActions and
  `policy/schema/iam.cedarschema` are authoritative for the grants.
  Placing a declaration is the bot domain's `iam:bot.place` on the
  instance ([bots.md](./bots.md)).
- **The routes as built** are `listApps`, `getApp`, `createApp`,
  `updateApp`, `deleteApp`, `listAppKeys`, `addAppKey`,
  `deleteAppKey`, `acceptInstallationActions`,
  `createInstallation`, `listInstallations`, `getInstallation`,
  `deleteInstallation`, `grantInstallationBotHosting`,
  `withdrawInstallationBotHosting`, and the instance routes under
  `/v1/orgs/{org}/installations/{installation}/instances`; the bot
  domain's declarations and report hang from an instance there
  ([bots.md](./bots.md)).
  garam's `api/openapi.yaml` §app, §installation and §instance are
  authoritative for them. An instance of another installation is
  answered 404, as one that is not there is. An app the organization
  may not install is answered as one it cannot see.
- **An installation and an instance are an organization's alone**
  ([ADR-0323](./adr/0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md)).
  No person installs an app or holds an instance, so there is no route
  under `/v1/me` for either, and both tables require `org_grn`
  (`platform/migrations/000144_personal_ownership_removed.up.sql`, which
  removed what a person held under ADR-0250 and ADR-0254).
- **The records are held by the tables, not by the code alone.**
  000088 holds one installation per app and organization, an
  installation's GRN naming its app's slug, an instance's GRN naming
  its installation's organization, and an app's GRN naming its owner
  or `root`. `CreateInstance` holds the installation's row and then
  counts its instances in a statement of its own, which reads after the
  lock is granted, so two creations racing an app set to `one` admit
  one. Deleting an installation holds the same row, deletes its
  instances, and their keys and tokens with them, and answers the
  instances it deleted, which the route waits on in the policy feed;
  deleting an organization first ends its own apps and its own
  installations through `Lifecycle.EndOrg`, so the policies other
  organizations wrote for them are purged, and then deletes the
  organization, whose cascade deletes the rows.
- **A slug is taken for good.** Every app's insertion writes its slug
  to `app_slugs`, which references nothing, in the same transaction
  (`platform/migrations/000099_app_registration.up.sql`). No
  organization registers `garam` or a slug starting `garam-`, which
  leaves them to platform apps seeded later.
- **A deletion first retires the app.** A retiring app is installable
  nowhere, so none lands behind the uninstalls, and a delete that
  failed part way stays so until it is asked again. An install that
  committed before the retirement and writes its `permit`s after the
  purge reads its installation again once they are written, and purges
  them itself when it is gone (`Lifecycle.GrantInstallation`).
- **An uninstall another organization did not ask for is told to it.**
  Deleting an app, making it private from the command and deleting its
  owner each record why in `installation_endings`, in the transaction
  that uninstalls, and `listOrgEvents` answers it
  ([ADR-0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
  decision 3).
- **A review is one numbered submission.** A change that asks for
  something else replaces it under the next number, and the commands
  name the number they decide, so a replaced one is not approved.
  `garam app approve <grn> <number>` and
  `reject <grn> <number> --reason <text>` decide it;
  `unpublish <grn>` makes the app private and uninstalls it from every
  organization but its owner's; `delete <grn>` deletes it. Each refuses
  a platform app, which only the deployment changes. The owner reads
  the pending submission and a rejection's reason; no other
  organization does. In a public app only what it adds waits there: a
  dropped action or bot-hosting request leaves the approved request
  with the update that drops it.
- **An installation holds what its owner accepted.** Its record keeps
  the accepted actions, and its `permit`s are those.
  `acceptInstallationActions`, under `iam:installation.update`, names
  the app's whole approved request and writes the missing `permit`s as
  the caller. An action the approved request loses is purged from each
  installation by the update or approval that dropped it, with bot
  hosting and its bot tokens where the app stopped asking for it.
  Repeating the update, the command or the acceptance completes one
  that failed part way.
- **A registered app's key is exchanged for an opaque token.** Its owner
  sets at most two public RSA keys, each named by its RFC 7638
  thumbprint; a JWK sent with another `kid` is refused. The assertion
  is an installation's, its `aud` the issuer identifier, and names no
  `audience`; the answer is a `garam_it_` token held as a hash and
  read from the database on every use, so withdrawing the key,
  uninstalling and deleting the app refuse the next one. No route
  accepts it yet: the event log that does is unbuilt (#2083).
- **An installation and an instance are fed to the policy service**,
  as `Iam::Installation` in its organization's `Iam::OrgMembers` beside
  its `Iam::Org`, and `Iam::Instance` in its installation, each with
  its organization
  (`platform/migrations/000089_policy_outbox_apps.up.sql`).
  Creating and deleting either waits for the service to hold the
  change (ADR-0165).
- **A token reaches the machine operations its app lists, read on
  every request.** An instance's token is resolved joined to its
  installation and its app, and `machineapi.ConfineApps` admits it on
  the app system's own routes (the registration, the exchange and the
  rotation) and on each `"<METHOD> <path>"` its app's
  `machine_operations` lists, as the machine listener's router matches
  it, and refuses it 401 everywhere else. garam-bot-connector's list
  is the cluster-connection declarations and reports routes, and the one
  that says whether a run of a bot stands (machine-identity.md §The run a
  bot's token is for).
- **An install writes its grants as the owner who installed.** Each
  action the app requests must be requestable, its manifest listing
  `Iam::Installation` and `Iam::Instance` among its principals
  (`app.Requestable`, against `grn.Actions()`); an app requesting any
  other is refused 500 before anything is written, since garam wrote
  its record. No declared action is requestable yet, so
  garam-bot-connector requests none and its install writes no
  `permit`. Past the feed's wait, the route purges the `permit`s an
  earlier incarnation's install wrote, those naming the installation
  under `install-` (`app.GrantPrefix`), and nothing else: a guardrail
  or any other policy a person wrote naming the installation, before
  the install or between incarnations, stands. It then creates and
  activates through the relay one `permit` per action and per entity
  of the scope, `principal in` the installation, so each instance,
  whose parent it is, holds it, and `resource in` the organization or
  the project, under `install-<incarnation>-<action hash>-<n>`, so one
  action's are purged alone. A failure of any
  write uninstalls, on a context of its own bounded at 30 seconds so a
  client that left does not stop it, and answers the failure. A
  process that ends between the installation's write and its last
  `permit` leaves an installation holding fewer grants than it
  requested: that denies rather than allows, and its owner repairs it
  by uninstalling and installing again.
- **An uninstall purges, deletes, and purges again.** The route asks
  the policy service's `PurgePolicies`, for the administrator who
  uninstalled, with the installation and the instances it holds:
  every policy of the organization any version of which names one of
  them goes, whoever wrote it and wherever it names it
  (`policy/README.md` §Callers). It then deletes the installation with
  its instances, and purges again with the installation and the
  instances the deletion answered, for a policy written or an instance
  created between the two. A failure of the first purge leaves the
  installation standing, so the uninstall can be asked again; only a
  failure of the second leaves policies naming a GRN no record holds,
  and an instance's identifier is never minted again.
- **An installation exchanges its app key for the issuer's token.**
  For a platform app, the service keys file names a set by a
  first-party service's name or a platform app's slug, each a slug,
  and an installation's identifier is its app's slug, so its keys are
  found with no lookup.
  An assertion with `client_id`, `iss` and `sub` the installation's
  GRN, signed by a key of that set, is verified
  (`identity.Principals.AuthenticateInstallation`); the
  installation's row is held, its app's `issuer_audiences` must list
  the requested audience, and the jti is spent in the database.
  The answer is the issuer's JWT of that audience, `sub` the
  installation (`identity.Issuer.IssueFor`). `issuer_audiences` is
  written by the platform alone (`000090`); the connector's is empty,
  so its installations exchange for nothing. The policy service accepts
  the `codehub` installation as a caller.
- **The owner grants bot hosting apart from the requested actions**
  (ADR-0192 decision 10). `grantInstallationBotHosting` writes and
  activates, as the owner, a `permit` of `iam:bot.host` whose
  principal and resource are the installation itself, under
  `install-<incarnation>-bot-host`, so an uninstall's purge and a
  reinstall's take it. `withdrawInstallationBotHosting` deletes it,
  whatever the app now asks, and then revokes the bot tokens minted for
  the installation's instances; the declarations placed on them stay
  until the organization tombstones them. Both are
  `iam:installation.update`, and a grant for an app that does not ask
  to host bots is refused 400. The gates read the app's flag as well
  as the policy service, so a broader permit an owner writes does not
  host bots for an app that does not ask to. An installation's
  `botHosting` is the policy service's answer to that question. What
  the grant opens is [bots.md](./bots.md)'s. The console shows it on
  the installed app's Overview where the app asks to host bots (or the
  installation holds the grant): its state, and for a caller the
  server allows `iam:installation.update` on the installation, a
  control to grant or withdraw it. Installing lands on that page and
  grants nothing; the withdrawal's dialog says first that the live bot
  tokens are revoked and the declarations stay.
- **Registration is throttled per source address** at
  `GARAM_INSTANCE_REGISTRATION_LIMIT` a minute, ten unless set
  (`deploy/charts/garam/README.md` is authoritative for the value),
  on the terms [clusters.md](./clusters.md) states for a cluster.

## Rationale

- Why one system and not a kind per connected thing, and why the
  connector is an ordinary app: the owner's direction recorded in
  ADR-0192 §Context.
- Why an installation is named by its app's slug, with a project
  scope rather than more installations: a service derives its
  principal from the organization with no lookup, as ADR-0129's did.
- Why installing is the owner's: an install writes `permit`s
  (ADR-0145 item 4).
- Why registration by organizations is built now: the owner's
  direction; why public apps are reviewed: the PM's decision (ADR-0192
  §Context).
- Why the floor is a list the requested-set check reads rather than a
  manifest check, and why an instance's last contact, which every
  app's token resolution writes, stays here and not in the bot
  domain: ADR-0193.
- Why webhooks are signed by the issuer key under a type of their own:
  garam already publishes that key set (ADR-0141), and a distinct
  `typ` and audience keep an event from being taken for a token.

## Open questions

- Not yet built, each its own issue: the events feed, webhooks and
  their URL, the console pages of registration (#2083); the
  cluster-connection split (#2084).
- No route changes an installation's scope, and no setting for the
  browser-facing API is written for a registered app.
- Deleting an organization deletes its apps by cascade, so another
  organization's installation of one goes with no purge of its
  policies.
- The install screen lists each requested action by its id, not with
  the registry's description of it: `GET /v1/registry` serves none per
  action, so the sentence above describes what the screen is for and
  the screen shows what the API can give. Closing it takes a
  description in the registry's answer, which is a backend change.
- An instance has no rename: the console reads an instance's kind,
  last contact, declared bots ([bots.md](./bots.md)) and keys, and
  creates, reissues, revokes and deletes.
