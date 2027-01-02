# What a deployment must give each garam process

For each of the four images, what any deployment must provide and what
the process does with it, read off the source, so that a deployment that
is not the Helm chart is written from this document.

`garam serve authz`, the earlier policy engine, is removed
([ADR-0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)),
and with it `GARAM_AUTHZ_ADDR`, `GARAM_GRPC_ADDR` and
`GARAM_METRICS_ADDR`: no entry below lists them. Entries that cite a
line of `serve.go`, `machine.go`, `cli.go` or `shutdown.go` cite the
commit below, and those files have changed since.

Every claim holds at commit
`210b58da3bcdf9b4e3fd5346dca01a74f9d80e4e`, read from the files cited,
and is not checked against any later one. The exceptions are the
`GARAM_TRANSIT_*` entries for `serve machine`, which follow the change
of #1833 (ADR-0152), whose line numbers differ from that commit's in
`machine.go` and `platform/internal/message/transit`; and what cites
ADR-0379, which follows the change that added it.

## Contents

- What it is
- Reading the entries
- The images
- garam/server: serve api
- garam/server: serve machine
- garam/server: migrate
- garam/console
- garam/site
- garam/policy: serve and migrate
- Public names
- codehub as a caller
- Databases
- Secrets and key material
- Cowork root key
- Cowork file store
- The email of bots
- Garam staff access
- Not established

## What it is

This document owns what each process needs from its surroundings that
is not a value the chart sets. It uses no orchestrator's terms and maps
none of this onto any deployment kind.

- Every value, default and rendered mount a deployment sets stays in
  `deploy/charts/garam/`, which is authoritative for it
  ([deployment-contract.md](./deployment-contract.md) §What it is).
  Where an entry below needs a setting explained,
  `deploy/charts/garam/README.md` §Values a deployment must supply,
  §Key material and secrets, §The policy service and §Delivering the
  policy feed carry the explanation and this document routes to them.
- What the binary does with what the chart sets, and what is not known,
  stays in [deployment-contract.md](./deployment-contract.md), which
  this document does not restate: §What readiness reports,
  §What the binary enforces about key material, §Termination, §The
  migrate job and §Not established.
- The chart deploys `garam/server`, `garam/console`, `garam/site` and
  `garam/policy`: the four images a release publishes
  ([deployment-contract.md](./deployment-contract.md) §What it is).
- Where a state of the code is unbuilt it is said so before it is
  described; nothing below describes a mechanism the source does not
  contain.

## Reading the entries

- A path without a directory in a `garam/server` entry is under
  `platform/internal/cli/`; in a `garam/policy` entry, under
  `policy/crates/server/src/`; in a console or site entry, under that
  app's `src/`.
- A setting is **required** where the process refuses to start without
  it, and **optional** otherwise. A name alone says nothing about which.
- A setting listed as read is read from the process environment. The
  platform's only environment read is `envOr` (`cli.go:248`), and the
  names it can read are declared once (`cli.go:200-242`).
- "Exit 1" is any error returned from `garam`'s `main`
  (`platform/cmd/garam/main.go`).
- Counts are of what the entry lists and are repeated in the table
  below.

| Entry | Settings | Files | Listeners |
|---|---|---|---|
| `serve api` | 15 | 2 | 1 |
| `serve machine` | 22 | 8 | 2 |
| `garam migrate` | 2 | 0 | 0 |
| `garam/console` | 2 (+3 image) | 0 | 1 |
| `garam/site` | 4 (+3 image) | 0 | 1 |
| `policy serve` | 7 | 3 | 2 |
| `policy migrate` | 1 | 0 | 0 |

## The images

Four repositories, one tag per release
(`.github/workflows/release.yml`). Each is built from one
Dockerfile under `deploy/local/`.

| Image | Built from | Runs as | Command |
|---|---|---|---|
| `garam/server` | `Dockerfile` | `garam`, uid 10001 | `ENTRYPOINT ["garam"]` |
| `garam/console` | `Dockerfile.web`, `APP=platform-web` | `node`, uid 1000 | `CMD ["node", "server.js"]` |
| `garam/site` | `Dockerfile.web`, `APP=site-web` | `node`, uid 1000 | as the console |
| `garam/policy` | `Dockerfile.policy` | `policy`, uid 10001 | `ENTRYPOINT ["policy"]` |

- Sources: `deploy/local/Dockerfile:51-77`,
  `deploy/local/Dockerfile.policy:36-50`,
  `deploy/local/Dockerfile.web:45-77`. The uid of `node` is the chart
  README's (`deploy/charts/garam/README.md` §What it renders), not read
  from the base image.
- `garam/server` and `garam/policy` are scratch images
  with the binary, a CA bundle and a passwd and group file naming the
  account, so a command that needs a shell, a file utility or `curl`
  has none to run. `garam/server` carries its
  migrations at `/app/migrations`; `garam/policy` carries none, since
  its migrations are compiled into the binary
  (`deploy/local/Dockerfile.policy:20-21`,
  `policy/crates/server/src/lib.rs:87-92`).
- The web image sets `NODE_ENV=production`, `HOSTNAME=0.0.0.0` and
  `PORT=3000` and exposes 3000 (`deploy/local/Dockerfile.web:49,76-77`).
  Its working directory is `/app/<app>` and the server is Next.js
  `output: "standalone"` (`platform-web/next.config.ts:12`,
  `site-web/next.config.ts:12`).
  The image sets placeholder `*.invalid` values for the address
  settings at build and the runtime values replace them
  (`deploy/local/Dockerfile.web:36-37`). The local stack probes it with
  `wget` against `/readyz`, so the node image carries a shell and
  `wget` (`deploy/local/docker-compose.yml`, the web services'
  healthchecks); the Go and Rust images carry neither.
- The local stack (`deploy/local/docker-compose.yml`) is the one place
  the server, console, site and policy images run together, and it does not cover everything here:
  it sets `GARAM_POLICY_ADDR`, `GARAM_POLICY_CA_FILE`,
  `GARAM_POLICY_SIGNING_KEY_FILE` and `GARAM_POLICY_TOKEN_ISSUER` on the
  api and runs `garam policy-feed start` once the api's database is
  migrated (`deploy/local/docker-compose.yml`, the `policy-keys` and
  `policy-feed` services). It also runs the machine listener and turns
  the identity issuer on for the api and the listener (the
  `machine-material` and `machine` services). What it orders by
  `depends_on` is its own choice and is stated under each entry's Before
  start.
- The Go processes' only probe command is their own:
  `garam probe` and `policy probe <url>`, an HTTP GET
  that fails unless the answer is 200
  (`policy/crates/server/src/probes.rs:63-86`,
  `platform/internal/cli/cli.go:147`).

## garam/server: serve api

`garam serve api` is the browser API: the operations of the API
specification on one plaintext HTTP port, and `GET /metrics`,
`/healthz` and `/readyz` on a second (`serve.go`; [ADR-0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)).

**Settings.**

| Setting | Required | If unset |
|---|---|---|
| `GARAM_DATABASE_URL` | yes | exit 1, "GARAM_DATABASE_URL is required" (`connect.go:17-27`) |
| `GARAM_HTTP_ADDR` | no | `:8080` (`serve.go:153`) |
| `GARAM_METRICS_ADDR` | no | `:9090`; an address that cannot be listened on is refused at start (`observability.go`) |
| `GARAM_TRANSIT_ADDR` | yes, but in development | the root key the Cowork is sealed under; refused at start where neither this nor `GARAM_COWORK_DEV_KEY_FILE` is set, or both are (`cowork.go`, `coworkKeys`; ADR-0379) |
| `GARAM_TRANSIT_COWORK_KEY`, `GARAM_TRANSIT_CA_FILE` | with the address | refused at start; the first is the Transit key's name, `cowork-root` |
| `GARAM_TRANSIT_IDENTITY_FILE` or `GARAM_TRANSIT_TOKEN_FILE`; `GARAM_TRANSIT_AUTH_ROLE`, `GARAM_TRANSIT_AUTH_MOUNT`, `GARAM_TRANSIT_NAMESPACE`, `GARAM_TRANSIT_MOUNT` | as for `serve machine` | as for `serve machine`; the chart renders the identity file, a token of the pod's service account, unless told otherwise |
| `GARAM_COWORK_DEV_KEY_FILE` | no | for development and tests alone, in the place of Transit: an owner-only hex key file (ADR-0379) |
| `GARAM_COWORK_SEALING` | no | `true`; `false`, which the chart renders unless told, leaves the rows written before the sealing as they are (§Cowork root key) |
| `GARAM_SEAL_WORDS` | no | `false`: what bots are told and the words of orders are written in plaintext, and read whether sealed or not. The same for `serve api`, `serve machine` and `garam cowork`; the chart sets it from `api.sealWords` (§Cowork root key) |
| `GARAM_COWORK_S3_ENDPOINT`, `GARAM_COWORK_S3_REGION`, `GARAM_COWORK_S3_BUCKET`, `GARAM_COWORK_S3_PREFIX`, `GARAM_COWORK_S3_ACCESS_KEY_FILE`, `GARAM_COWORK_S3_SECRET_KEY_FILE` | no | no Cowork file store; set all six or none, and a part of them is refused at start (`platform/internal/cli/cowork_files.go`; ADR-0385). A store that is not reached is logged and does not stop the start |
| `GARAM_COWORK_FILE_LIMIT`, `GARAM_COWORK_FILES_LIMIT` | no | 500 MiB for one file and 10 GiB for an organization's; a positive number of bytes |
| `GARAM_COWORK_FILE_KEEP` | no | `168h`; a positive duration |
| `GARAM_ORG_EXPORTS_LIMIT` | no | 100 GiB for the files of companies' data together (ADR-0479); a positive number of bytes. They are in the Cowork file store and count toward no organization's limit. Past it an owner is told to ask again later |
| `GARAM_SESSION_TTL` | no | `168h`; an unparsable value is refused (`serve.go:81-83`) |
| `GARAM_COOKIE_SECURE` | no | `true`; an unparsable value is refused (`serve.go:85`) |
| `GARAM_API_TRUSTED_PROXIES` | no | the connection's peer is the client a password sign-up and a failed password sign-in are counted against, and a request to a webhook, so behind the site everybody shares one address's bounds: list the site before it takes sign-ins, and only addresses nobody else sends from; an entry that is neither an address nor a range is refused (`serve.go`; ADR-0353, ADR-0415) |
| `GARAM_API_EDGE_PROXIES` | no | nothing others send through too is in front of the listed proxies; where a CDN is, its ranges go here and not there, since one of them is passed once (`serve.go`; ADR-0415) |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` | no | no Google sign-in; the first two are set together or neither (`serve.go:215-234`) |
| `GOOGLE_APP_CLIENT_IDS` | no | the phone app signs in with Google only with ID tokens made for `GOOGLE_CLIENT_ID`; a comma-separated list of further client ids, refused at start without `GOOGLE_CLIENT_ID` (ADR-0452). The chart sets it from `api.google.appClientIds` |
| `APPLE_APP_CLIENT_ID` | no | no Sign in with Apple in the phone app; the iPhone app's bundle id, refused at start without `APPLE_CLIENT_ID` (ADR-0452). The chart sets it from `api.apple.appClientId` |
| `APPLE_CLIENT_ID`, `APPLE_TEAM_ID`, `APPLE_KEY_ID`, `APPLE_PRIVATE_KEY_FILE`, `APPLE_REDIRECT_URL` | no | no Apple sign-in; all five are set together or neither, and the key is read and parsed at start (`serve.go`, `appleProvider`; ADR-0235) |
| `GARAM_MACHINE_TOKEN_URL` | no | no assertion exchange; an absolute https URL when set (`platform/internal/operator/assertion.go:118-137`) |
| `GARAM_POLICY_ADDR` | no | no policy delivery, and no request that changes a membership waits for one; when set, the three below are required (`policy_delivery.go:127-151`) |
| `GARAM_LIVE_RELAY_PEER` | no | no live channel: the workspace port operations answer 503 `bot_not_connected`; when set, the SPIFFE settings are required and it must be a whole SPIFFE ID of the trust domain, the `serve machine` relay's (`live.go`, `relayTLS`; ADR-0347) |
| `GARAM_SPIFFE_TRUST_DOMAIN`, `GARAM_SPIFFE_BUNDLE_FILE`, `GARAM_SPIFFE_CERT_FILE`, `GARAM_SPIFFE_KEY_FILE` | with the peer | refused at start where the peer is set and any is missing (ADR-0337, ADR-0347) |
| `GARAM_PREVIEW_HOST` | no | no port preview: `openBotWorkspacePortPreview` answers 409 `preview_unconfigured`; when set, a host name, and the peer is required (`live.go`, `newLivePreview`) |
| `GARAM_POLICY_CA_FILE`, `GARAM_POLICY_SIGNING_KEY_FILE`, `GARAM_POLICY_TOKEN_ISSUER` | with the address | see above; the key is loaded at start (`policy_delivery.go:175`) |
| `GARAM_IDENTITY_ISSUER` | no | issuer off (`identity.go:26-56`); the chart does not render it (`deploy/charts/garam/README.md:348`) |
| `GARAM_IDENTITY_CLIENTS` | no | no client signs in by the authorization code, the console and the desktop app included, and `/oauth/authorize` refuses every request as an unknown client; the chart renders it with the issuer (`platform/internal/identity/clients.go`; garam ADR-0340) |
| `GARAM_MACHINE_ISSUER` | with the root file | an identity issuer equal to it is refused (`identity.go:26-56`); with `GARAM_MACHINE_SERVER_ROOT_FILE` set it is required, and answered as the machine listener's URL and origin beside each registration token (`connection.go`, `instanceConnection`; garam#2996) |
| `GARAM_MACHINE_SERVER_ROOT_FILE` | no | no connection is answered beside a registration token; set, the issuer above is required and a file holding no certificate is refused at start (`connection.go`, `instanceConnection`) |
| `GARAM_MAIL_SMTP_HOST` | no | no mail: an invitation with an address answers 409 `mail_unconfigured`, and every other `GARAM_MAIL_*` but the console URL set is refused at start (`platform/internal/cli/mail.go`; ADR-0359) |
| `GARAM_MAIL_SMTP_PORT` | no | `587` |
| `GARAM_MAIL_SMTP_USERNAME` | no | no SMTP authentication; set with no password, or a password with no username, is refused at start (`platform/internal/mail/smtp`) |
| `GARAM_MAIL_SMTP_PASSWORD`, `GARAM_MAIL_SMTP_PASSWORD_FILE` | with the username | refused at start where both are set; the file is read at start |
| `GARAM_MAIL_FROM` | with the host | refused at start where it is missing |
| `GARAM_MAIL_CONSOLE_URL` | with the host | refused at start where it is missing with the host, or is no origin; the console's origin, which a mailed link opens. Without it a person's webhooks answer 503, since their addresses begin with it (garam ADR-0428) |
| `GARAM_MAIL_REPLY_TO` | no | no Reply-To header |
| `GARAM_EMAIL_SIGN_UP` | no | off: no code is mailed and accounts are made with a username or a provider; true is refused at start without `GARAM_MAIL_SMTP_HOST` or `GARAM_API_TRUSTED_PROXIES` (`platform/internal/cli/mail.go`; §Turning on sign-up with an address) |
| `GARAM_ACCOUNT_DELETION` | no | off: `PUT /v1/me/deletion` answers 403 and nothing is asked for; a deletion asked for before is read, taken back and carried out (§The release that deletes accounts) |
| `GARAM_ORG_EXPORTS` | no | off: the routes of a company's data answer 409 `org_export_unconfigured`, and the console shows nothing of it. What was prepared before is deleted at its time either way. The chart sets it from `api.orgExports`. Turn it on once what the page says is true: email (garam-server#618) is in the file |
| `GARAM_REMOTE_DEVICES` | no | off: the routes of a person's remote devices do not exist ([remote-devices.md](./remote-devices.md)). `true` serves them to everyone, `false` to none, and the GRNs of accounts with commas between them to those alone; anything else stops the start. The chart sets it from `api.remoteDevices` |
| `GARAM_STAFF_READERS` | no | off: no account is garam's staff, and the routes they read by and those of an owner's grants do not exist. The GRNs of the accounts with commas between them, and anything else stops the start, as does `GARAM_SEAL_WORDS` off or a row in plaintext. The chart sets it from `api.staffReaders`. Nobody is named before §Garam staff access is gone through |
| `GARAM_REMOTE_PUSH_APNS_KEY_FILE`, `_KEY_ID`, `_TEAM_ID`, `_TOPIC`, `_ENVIRONMENT` | no | off: no iPhone is woken. All five or none: otherwise, or where one does not hold, the server logs an error and starts with no iPhone woken. The key file is owner-only, the environment `production` or `development`, and the api pods reach Apple's push service. The chart's `api.remotePush.apns` reads the key, its ID and the team's from one Secret (ADR-0450) |
| `GARAM_REMOTE_PUSH_FCM_CREDENTIALS_FILE`, `_CREDENTIALS_TYPE`, `_PROJECT_ID` | no | off: no Android phone is woken. All three or none, and otherwise as for APNs: an error and no Android phone woken. The type is `external_account` or `service_account`, the file of that one and owner-only, and the api pods reach googleapis.com. The chart's `api.remotePush.fcm`, which takes a `tokenAudience` with an `external_account` (ADR-0450) |
| `GARAM_DEFAULT_BOT_ENGINE` | no | `claude-code`: the engine a new bot is made with where its maker names none; a DNS label, refused at start otherwise. The chart sets it from `api.defaultBotEngine` (ADR-0437) |
| `GARAM_SKILL_CATALOG_URL` | no | off: the public skills answer 503 and no request leaves for a list. An https URL, refused at start otherwise; the api pods reach its host. The chart sets the published list from `api.skillCatalogUrl` (garam ADR-0431) |
| `GARAM_MAIL_EVENT_TOPICS` | no | `POST /mail/sns` is not served, so no bounce or complaint is heard and a bounced address is mailed again; a comma-separated list of SNS topic ARNs (ADR-0359) |

- Declarations: `cli.go:200-242`. What each Google, policy and issuer
  value means, and which are secrets, is routed in §Secrets and key
  material and §Public names.
- **The identity issuer is on only when both** `GARAM_IDENTITY_ISSUER`
  and `GARAM_POLICY_SIGNING_KEY_FILE` are set. The issuer set with no
  key is logged and leaves it off; the issuer and
  `GARAM_POLICY_TOKEN_ISSUER` both set and different, or the issuer
  equal to `GARAM_MACHINE_ISSUER`, is refused at start
  (`identity.go:26-56`;
  [deployment-contract.md](./deployment-contract.md) §The identity
  issuer is off until it is named).
- Google discovery runs at start, over HTTPS to Google, when Google
  sign-in is configured; a failure stops start (`serve.go:215-234`).

**Files.** `GARAM_POLICY_CA_FILE`, a PEM CA, read for the TLS to the
policy service, no mode enforced in what was read; and
`GARAM_POLICY_SIGNING_KEY_FILE`, an RSA PEM key of 2048 to 4096 bits
that only its owner may reach, whose owner is the process's uid
(`policy_delivery.go:175`, `platform/internal/signer/signer.go:68-76`,
`platform/internal/keyfile/keyfile.go:20-47`). Where set,
`GARAM_MAIL_SMTP_PASSWORD_FILE`, the SMTP password, read through the same
`keyfile` rules (`platform/internal/cli/mail.go`). The Transit files
are read by the same rules here and by `serve machine`: the identity file is read at
start and at each login, and the token file on every call, so a token
file not yet written fails a request and not the start.

**Listeners.** Two, both HTTP, plaintext, no TLS:
`GARAM_METRICS_ADDR`, for the probes and `/metrics`, and
`GARAM_HTTP_ADDR`, whose callers are browsers through the site's and the console's `/api` proxy
(`src/proxy.ts` of `site-web` and of `platform-web`). Either logs a
request it could not hand on by its route and the failure's code alone,
such as `Failed to proxy /api/v1/orgs/{org}: ECONNREFUSED`, and never by
its address (`src/lib/proxy-log.ts`).
Read timeout 30s, a request body bounded at 1 MiB and a file of the
Cowork or of an order at 8 MiB, keep-alives off (`cli.go:263,273`,
`serve.go:168-176,200`).

**Probes.** `/healthz` and `/readyz` on the metrics port. Readiness is
bounded at 2s and reports the database
(`platform/internal/health/health.go:17-72`, `serve.go:156,236-260`).
What readiness reports is
[deployment-contract.md](./deployment-contract.md) §What readiness
reports.

**Stop.** SIGINT or SIGTERM; in-flight requests get 10s, after which the
process logs "shutdown abandoned work in flight" and still exits 0
(`shutdown.go:18,24-26,34-55`).

**Before start.** `garam migrate` complete. No code reads the migration
version when `serve api` starts, so what it does against a database not
migrated is under §Not established.

**Calls.** PostgreSQL (`GARAM_DATABASE_URL`), OpenBao's Transit
(`encrypt`, `decrypt` and `rewrap` on the Cowork root key; ADR-0379),
the policy service where configured, Google where configured, and, where
`GARAM_LIVE_RELAY_PEER` is set, the `serve machine` replica
`live_channels` names as a record's holder, over HTTP/2 and SPIFFE
mutual TLS (ADR-0347). Where `GARAM_PREVIEW_HOST` is set, the same
listener answers `*.preview.<host>` before the API's middleware. Where
`GARAM_MAIL_SMTP_HOST` is set, it dials that host to send an
invitation's mail or a code's, requiring STARTTLS, and an
`sns.<region>.amazonaws.com` host over HTTPS for a signing certificate
or a subscription confirmation (ADR-0359). It holds one session
connection for `LISTEN`, from which a goroutine relays turn events
(`platform/internal/watch/postgres/postgres_relay.go:152`).

## garam/server: serve machine

`garam serve machine` is the machine listener: it terminates server
TLS itself and answers bots and the token exchange
(`machine.go:61-161`). The chart's README §Exposure is the cluster
owner's states the rule on what may stand in front of it.

| Setting | Required | If unset |
|---|---|---|
| `GARAM_DATABASE_URL` | yes | exit 1 (`connect.go:17-27`) |
| `GARAM_MACHINE_ADDR` | no | `:8443` (`machine.go:142`) |
| `GARAM_MACHINE_HEALTH_ADDR` | no | `:8444` (`machine.go:146`) |
| `GARAM_METRICS_ADDR` | no | `:9090`, as for `serve api` |
| `GARAM_MACHINE_TLS_CERT_FILE` | yes | refused at start (`machine.go:400`) |
| `GARAM_MACHINE_TLS_KEY_FILE` | yes | refused at start (`machine.go:400`) |
| `GARAM_MACHINE_SERVER_ROOT_FILE` | yes | refused at start (`machine.go:404-414`) |
| `GARAM_CA_KEY_FILE` | yes | refused at start (`platform/internal/ca/sealer.go:80-95`) |
| `GARAM_BOT_ACCESS_TOKEN_LIFETIME` | no | 1h; bounded 20m to 24h by `platform/internal/bot` |
| `GARAM_INSTANCE_REGISTRATION_LIMIT` | no | 10 registrations per client address a minute; `0` or anything but a positive whole number is refused at start (`cli.go`, `instanceRegistrationLimit`) |
| `GARAM_GIVEN_WORK_PER_ORG` | no | 600 starts of given work an hour, over the bots of an organization; anything but a positive whole number is refused at start (`cli.go`, `givenLimits`) |
| `GARAM_GIVEN_WORK_PER_BOT` | no | 60 starts of given work an hour, for one bot; anything but a positive whole number is refused at start (`cli.go`, `givenLimits`) |
| `GARAM_GIVEN_WORK_PER_ASKER` | no | 20 starts of given work an hour, between one who asks and one bot; anything but a positive whole number is refused at start (`cli.go`, `givenLimits`) |
| `GARAM_SLACK_CALLS_PER_WORKSPACE` | no | 60 starts a minute by calls from one organization's Slack; anything but a positive whole number is refused at start (`cli.go`, `givenLimits`) |
| `GARAM_MACHINE_ISSUER` | yes | refused at start; `message.ParseIssuer` (`platform/internal/message/signing.go:53-62`) |
| `GARAM_TRANSIT_ADDR` | yes, but in development | as for `serve api`: the root key what is written to a bot is sealed under; without it none of the other `GARAM_TRANSIT_*` may be set (`cowork.go`, `coworkKeys`; ADR-0379) |
| `GARAM_TRANSIT_COWORK_KEY`, `GARAM_TRANSIT_CA_FILE` | with the address | refused at start; the first is the Transit key `serve api` names, `cowork-root` |
| `GARAM_COWORK_DEV_KEY_FILE` | no | for development and tests alone, in the place of Transit: the file `serve api` is given |
| `GARAM_SEAL_WORDS` | no | `false`: what bots are told and the words of orders are written in plaintext, and read whether sealed or not. The same for `serve api`, `serve machine` and `garam cowork`; the chart sets it from `api.sealWords` (§Cowork root key) |
| `GARAM_TRANSIT_SIGNING_KEY` | no | the message signing keys are sealed under `GARAM_CA_KEY_FILE` (`machine.go`, `transitCustodian`; ADR-0104) |
| `GARAM_TRANSIT_TOKEN_FILE` or `GARAM_TRANSIT_IDENTITY_FILE` | one of the two with the address | refused when neither or both is set (`machine.go:441-447`) |
| `GARAM_TRANSIT_AUTH_ROLE` | with the identity file | refused without it, and beside the token file (`machine.go:449-456`) |
| `GARAM_TRANSIT_AUTH_MOUNT` | no | `jwt`; refused beside the token file (`machine.go:449-451`) |
| `GARAM_TRANSIT_MOUNT` | no | read with the address (`machine.go:422-462`) |
| `GARAM_TRANSIT_NAMESPACE` | no | no `X-Vault-Namespace` is sent, which is OpenBao's root namespace; refused without the address |
| `GARAM_MACHINE_TOKEN_URL` | no | no assertion exchange; with the service-keys file or the JWKS URLs set it must end in `/oauth/token` (`identity.go:110-121`) |
| `GARAM_IDENTITY_ISSUER` | no | issuer off (`identity.go:26-56`); the chart does not render it (`deploy/charts/garam/README.md:348`) |
| `GARAM_POLICY_SIGNING_KEY_FILE` | no | issuer and principal exchange off; the exchange answers 503 |
| `GARAM_POLICY_TOKEN_ISSUER` | no | read only for the equality check (`identity.go:26-56`) |
| `GARAM_IDENTITY_SERVICE_KEYS_FILE` | no | no platform app's installation authenticates (`identity.go:65-100`); the chart does not render it (`deploy/charts/garam/README.md:349`) |
| `GARAM_IDENTITY_SERVICE_JWKS_URLS` | no | every app is read from the keys file; the chart renders it from `identity.serviceJwksUrls` |
| `GARAM_LIVE_RELAY_ADDR` | no | no live channel: the channel's route answers as any route the process does not serve; when set, `GARAM_LIVE_RELAY_PEER`, `GARAM_POD_IP` and the SPIFFE settings are required (`live.go`, `newLiveChannel`; ADR-0347) |
| `GARAM_POD_IP` | with the relay address | the relay's origin, `https://<pod IP>:<port>`, recorded in `live_channels`; refused without it |
| `GARAM_LIVE_RELAY_PEER` | with the relay address | the whole SPIFFE ID of `serve api`, the only client the relay accepts |
| `GARAM_SPIFFE_TRUST_DOMAIN`, `GARAM_SPIFFE_BUNDLE_FILE`, `GARAM_SPIFFE_CERT_FILE`, `GARAM_SPIFFE_KEY_FILE` | with the relay address | refused at start where any is missing (ADR-0337) |

- **Files**, eight, by rule
  (`platform/internal/keyfile/keyfile.go:20-47`; owner-only means no
  group or other permission bit and the owner is the process's uid, read
  from the open descriptor):
  - `GARAM_MACHINE_TLS_CERT_FILE`: public; re-read at every TLS
    handshake (`platform/internal/keyfile/pair.go`).
  - `GARAM_MACHINE_TLS_KEY_FILE`: owner-only; re-read at every
    handshake, so a replaced pair takes effect with no restart.
  - `GARAM_MACHINE_SERVER_ROOT_FILE`: public; read once at start; it
    must hold a PEM certificate (`machine.go:404-414`).
  - `GARAM_CA_KEY_FILE`: owner-only, hex
    (`platform/internal/ca/sealer.go:80-95`).
  - `GARAM_POLICY_SIGNING_KEY_FILE`: owner-only RSA PEM, 2048 to 4096
    bits (`platform/internal/signer/signer.go:68-76`). A bot's next-message
    suggestion (ADR-0423) is sealed from it, so `serve api` and `serve
    machine` must hold the same key: with two, the suggestion is dropped
    and a warning logged, and nothing else changes.
    A person's place on a page (ADR-0428) is sealed from it too, between
    the `serve api` processes: with two keys among them, a place is
    dropped by a process that holds the other.
  - `GARAM_TRANSIT_TOKEN_FILE`: owner-only
    (`platform/internal/message/transit/tokens.go:44`).
  - `GARAM_TRANSIT_IDENTITY_FILE`: its group may read it, and root may
    own it, which is how a kubelet projects one; refused where its group
    can write it or any other user reach it (`keyfile.go`,
    `ReadProjected`; ADR-0379). Read at start and at each login
    (`platform/internal/message/transit/tokens.go`, `login`).
  - `GARAM_IDENTITY_SERVICE_KEYS_FILE`: public JWKS by service name,
    read at start and again on every authentication
    (`identity.go:65-100`); no mode is enforced.
  - `GARAM_IDENTITY_SERVICE_JWKS_URLS`: not a file; the process calls
    each https URL it names, verified against the system roots.
  - `GARAM_TRANSIT_CA_FILE`: a CA file read for Transit's TLS
    (`machine.go:425`); its mode is not established.
- **Listeners.** `GARAM_MACHINE_ADDR`: HTTPS, which the process
  terminates with the pair above (`ListenAndServeTLS`,
  `machine.go:157`); no client certificate is asked for. Read timeout
  30s, body bound 1 MiB (`machine.go:347-352`). Callers: bots;
  codehub at `/oauth/token` and `/oauth/introspect` (§codehub as a
  caller).
  `GARAM_MACHINE_HEALTH_ADDR`: HTTP, plaintext, `/healthz` and
  `/readyz` (database). `GARAM_METRICS_ADDR`: HTTP, plaintext,
  `/metrics` (`machine.go`).
- **Assertion audience.** An installation's assertion names as `aud`
  `GARAM_IDENTITY_ISSUER` as the only value, with `typ`
  `client-authentication+jwt` or `JWT`. An `aud` naming the endpoint's
  URL, a list or another string is refused as a bad client, and the
  operator exchange takes the URL form only
  (`platform/internal/operator/assertion.go`,
  [machine-identity.md](./machine-identity.md) §A platform app's
  principal). The token URL must still end in `/oauth/token` where the
  service keys or the JWKS URLs are set (`identity.go:110-121`). An
  unknown organization answers 400 `unauthorized_client`; every other
  failure is `invalid_client`.
  `GARAM_LIVE_RELAY_ADDR`, where set: HTTPS over HTTP/2 with mutual
  TLS 1.3, which takes only the SVID `GARAM_LIVE_RELAY_PEER` names;
  its caller is `serve api` (ADR-0347). The live channel's route on
  `GARAM_MACHINE_ADDR` is held open for as long as the connector keeps
  it.
- **Stop.** The TLS listener through `serveHTTP`, 10s as `serve api`;
  the health listener has no graceful stop (`machine.go:150,157`).
- **Before start.** `garam migrate` complete; the same absence.
- **Calls.** PostgreSQL, the policy service, and Transit where
  `GARAM_COWORK_DEV_KEY_FILE` does not take its place.

## garam/server: migrate

`garam migrate` applies pending migrations and exits, listening on
nothing (`migrate.go:16-54`). What it does on failure and in concurrent
runs is [deployment-contract.md](./deployment-contract.md) §The migrate
job.

- Settings, two: `GARAM_DATABASE_URL`, required, exit 1 when unset;
  `GARAM_MIGRATIONS_DIR`, default `migrations`, which resolves to
  `/app/migrations` under the image's working directory
  (`migrate.go:27`, `deploy/local/Dockerfile:46-76`).
- Files: the directory of migrations, read; 143 files, the last version
  `000074` (`platform/migrations/`).
- It runs as the image's uid and needs a PostgreSQL role that can create
  tables, functions and triggers in its database; the DDL is in
  `platform/migrations/*.up.sql`, and the exact privileges are not
  established.

### The release that draws identifiers

Migration 000218 gives every account the row of how it signs in, and an
api of a version before finds no account made after it (garam ADR-0421).

1. **The site first.** An api of the version before ignores what the
   newer site adds, and the newer api makes no account for a site of the
   version before, which never says the person's age was confirmed.
2. **A backup of garam's database**, looked at right before the api.
3. **The api with `api.recreate: true`**, so every api of the version
   before stops before the first new one starts. The release after goes
   back to `false`.
4. **There is no way back to the version before** once anybody made an
   account: undoing the migration is refused then, and a fault is mended
   by a later release.

The migration stops and changes nothing where an account's identifier is
of a shape it does not know: Google's number, `apple-` and 32 hex digits,
or `local-` and a username. `garam migrate` then leaves version 218
marked dirty ([deployment-contract.md](./deployment-contract.md) §The
migrate job), and every later run refuses until
an operator sets the version back to 217.

### Turning on sign-up with an address

`api.emailSignUp` in the chart, `GARAM_EMAIL_SIGN_UP`, mails codes to
sign up and to replace a forgotten password (garam ADR-0421;
[sign-in.md](./sign-in.md) §Signing up with an address). It is off until
a deployment turns it on, after these:

1. **The mail service knows of it.** It carries invitations and codes,
   up to 2,000 codes a day and 300 an hour, and one more mail for each
   code that replaced a password: 4,000 a day at most beside the
   invitations.
2. **`api.trustedProxies` names every proxy of the deployment's own.**
   Codes are counted by client, and the api does not start without it.
3. **The site offers it.** From then on an account with a username is
   not made any more, so a site of before leaves only the providers. Its
   server passes the `garam_known` cookie both ways and
   `x-forwarded-for` on, for signing in, asking for a code and using
   one: without them no browser is known and everybody is one client.
4. **A code arrives** in the inbox of the mail services people use, and
   not among the spam.

`garam_email_codes_total` counts the codes asked for by `result`:
`sent`, `limited`, `suppressed` or `unsent`. Warn an operator where a
day's `sent` passes 1,000, half of what a day takes:
`sum(increase(garam_email_codes_total{result="sent"}[1d])) > 1000`.

Turning it off mails no more codes. Accounts made with an address go on
signing in with their password, and a forgotten one waits.

**Letting an address be mailed again.** One that bounced or reported
garam's mail is refused 409 `mail_suppressed`. Once the person who holds
it asks, an operator runs `garam mail allow` where `garam migrate` runs
and types the address on standard input, never as an argument. The mail
service may keep a list of its own, which the address has to leave too:
with Amazon SES, the account's suppression list.

### Turning on Sign in with Apple

The five `APPLE_*` settings turn it on, and `APPLE_APP_CLIENT_ID` turns
it on in the iPhone app (garam ADR-0462; [sign-in.md](./sign-in.md)
§What Apple tells garam). In Apple's developer account, before that:

1. **The address of the notices** is registered on the primary App ID,
   the only kind Apple takes one on: the site's origin with
   `/api/v1/auth/apple/notifications`, served over TLS 1.2 or later.
   Until it is, a person who takes their consent back at Apple stays
   signed in to garam.
2. **The domain garam mails from** is registered for the private email
   relay. Otherwise no code or notice reaches an address of Apple's own.

`apple notice taken` in the api's log says one arrived, with its event
and time, and `apple notice refused` that something else did.

### The release that deletes accounts

A person may ask for their account to be deleted, and it is erased
seven days later (garam ADR-0420; [users.md](./users.md) §Deleting an
account).

`api.accountDeletion` in the chart, `GARAM_ACCOUNT_DELETION` on the api
and the console, takes the request. It is off until a deployment turns
it on, once its privacy policy is published. Keeping an account, erasing
one at its date and `garam account-deletion` do not depend on it.

1. **The site first.** It has to answer 403 `account_closing` with the
   page where the person keeps the account.
2. **The api with `api.recreate: true`**: an api of the version before
   does not know an account that is being deleted, so none runs beside
   the new one.
3. **An alert on `garam_account_deletions_stuck != 0`.** It counts the
   accounts an hour or more past their date, read from the database
   before each look and after each account, and is -1 where they could
   not be counted. The log line "account not erased" beside it says why.
   Where organizations the person alone owns are in the way it names
   them, and an operator finds each another owner or deletes it.
4. **There is no way back to the version before while a deletion
   waits.** `SELECT count(*) FROM users WHERE deletion_requested_at IS
   NOT NULL` tells whether one does; a fault is mended by a later
   release.

The provider of an app connection is asked once to revoke what the
person had connected. garam keeps nothing to ask with again, so where
the provider did not answer, the person ends it there.

### The release that has services erase

The deletion of an account or an organization asks each service, and
`service_erasures` keeps what each answered
([users.md](./users.md) §Deleting an account,
[organizations.md](./organizations.md)).

1. **An alert on `garam_org_deletions_stuck != 0`.** It counts the
   organizations an hour or more into being erased, and is -1 where
   they could not be counted. The log lines "organization not erased"
   and "a service did not erase" beside it say why.
2. **Going back past a release that added a service stops every
   erasing**: a program that finds a row of a service it does not know
   erases nothing, whose ever it is. The newer release goes on with
   them.
3. **Going back past this release** leaves an organization being erased
   as it is, with what Cowork held of it possibly gone; its owner
   deletes it again. The down migration lets such a deletion lapse after
   ten minutes, and a rollback of the program alone does not.

### The release that removes the move of tasks

No task of before is moved, and a migration marks every organization
moved (ADR-0499).

1. **After the release of ADR-0494, with no `api` older than that one
   left running.** An older `api` makes an organization without the
   mark, which nothing marks after this release, and its tasks answer
   nothing.
2. **`api.moveTasks` and `GARAM_TASKS_MOVE` are gone** from the chart
   and the program; drop them from the values.
3. **There is no way back to a release that kept the tasks of before.**

### Restoring a backup

A backup says of each account and organization what stood when it was
made. A deletion taken back since stands in it again, with a date that
may have passed; one asked for since is not in it; an account or an
organization deleted since is there; and so is each sign-in that ended
since. An api that starts on it would act on that. So after restoring
one, however young, and before any api runs, the deletions of the
database being replaced are carried over. The commands run where
`garam migrate` runs, with the api's `GARAM_IDENTITY_ISSUER` where it
has one: both compare it, so a file of another environment is refused.

1. **Every api is stopped**, and stays so to step 7.
2. **What the replaced database says is saved**, from the release that
   runs beside it: `garam account-deletion save deletions.json`. It
   makes the file, readable by its owner alone, and writes over none.
   The file names accounts and organizations by GRN alone, with when it
   was saved and which database it is of. That database keeps which
   files were saved from it, so one saved after the backup was restored
   in its place is refused in step 5, as is one from before an earlier
   restore. Such a file is deleted and never used again: the same backup
   restored once more does not know it, and would take it. Where the
   replaced database is gone by then, step 5 runs with `--lost`.
3. **The policy service's database is read where step 2 could not be
   done**, before it is emptied in step 6. Each `entity_id` of its
   `entities` with `entity_type = 'Iam::User'` and a null `document` is
   somebody it does not know, who may have been erased or only refused
   by it. It is a list for a person to check and never one to erase by.
4. **The backup is restored and `garam migrate up` runs**, since a
   backup may be older than what step 5 writes.
5. **The deletions are carried over**:
   `garam account-deletion restore deletions.json`, with the
   `GARAM_TRANSIT_*` and `GARAM_SEAL_WORDS` settings of the api, prints
   what it would do, with how many accounts and organizations the database holds and
   which are erased, deleted and handed over. A person reads that, and
   the same command with `--confirm` does it:
   - An organization that is not in the file is deleted again, with what
     it holds. One of the same GRN that was made at another time is
     another organization.
   - A deletion that stands in the backup and not in the file is taken
     back.
   - Who asked since is cut off, and who was erased is erased. An
     account whose erasing had not begun when the file was saved is
     given the time since on top, and one day more for the time before
     that and until step 7, in which nobody can sign in to keep it.
   - An organization that stays, and that only those accounts own in the
     backup, is given the owners it had in the replaced database. Where
     all of them joined after the backup it is printed as without an
     owner, and its owner in the backup is left, cut off and with no way
     back, until the command is run again with
     `--owner <organization GRN>=<user GRN>`. No other organization
     takes one.
   - Every sign-in ends, of bots on people's own computers too, and
     every app connection goes, since one that ended after the backup
     would be good again. Everybody signs in and connects their apps
     again.
   - What owners allowed Garam staff to read is ended, for the same
     reason. An owner who still wants it allows it again.
   - The records of all this are kept, so the next restore knows of
     them.

   It ends with an error that names each account left, and is run again
   until it does not. After that the same file is refused, since it
   would undo what people chose in between. Where step 2 could not be
   done, `restore --lost` takes the place of the file. Everybody whose
   deletion stands in the backup is given seven days from now to keep
   the account, and an account a person established was erased is named
   with `--erased <user GRN>`; one that is not there is refused. An
   organization such an account alone owns is given to whom `--owner`
   names. Who asked after the backup is not known and asks again, and an
   organization deleted after it is deleted again by its owner. `--lost`
   is never run after step 7.

   A person then looks for what else was undone after the backup and
   stands again: members who were removed, invitations that were
   cancelled, and the keys of clusters that were taken away.
6. **The policy service's entities are rebuilt**, because the restored
   database's sequence is behind what the service has seen
   ([ADR-0140](./adr/0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md)):
   `TRUNCATE entities CASCADE` in its database, then
   `garam policy-feed start`.
7. **The api starts.** It is opened once `garam policy-feed status` says
   nothing is pending and `garam_account_deletions_stuck` is 0.
8. **`deletions.json` is deleted**, wherever it was copied to: it says
   who deleted an account.

## garam/console

`garam/console` is the web app a signed-in person uses, Next.js on port
3000 (`deploy/local/Dockerfile.web:49,76-77`).

| Setting | Required | If unset |
|---|---|---|
| `GARAM_API_URL` | yes | the schema fails when the proxy module loads, which is the first request; the process stays up and every request, probes included, answers 500 (`env.ts:9-12`, [ADR-0150](./adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md)) |
| `GARAM_SITE_URL` | yes | the same (`env.ts:17-20`) |
| `GARAM_CONSOLE_URL` | yes | the same; the console's own public origin, under which its sign-in's redirect URI is (`src/lib/oidc.ts`, garam ADR-0340) |
| `GARAM_ACCOUNT_DELETION` | no | off: the Sign-ins page offers no deletion; the api has the same variable, and the chart sets both from `api.accountDeletion` |
| `GARAM_HELP_PAGE` | no | off: the console's bar has no Help link; the site has the same variable, and the chart sets both from `site.helpPage` |

- All of them are read when a request arrives and not at build
  (`env.ts:13-16`, `deploy/local/Dockerfile.web:31-37`). `GARAM_API_URL`
  is the address the api answers at from inside the deployment; the
  browser never sees it (`env.ts:6-8`).
- **Files.** None.
- **Listener.** One: `PORT`, default 3000, HTTP, plaintext. Callers:
  browsers, behind the console's public name.
- **Probes.** `/healthz` and `/readyz` on port 3000, both answering
  `ok` with no read of the api (`src/app/healthz/route.ts`,
  `src/app/readyz/route.ts`, `src/lib/probe.ts:7-11`;
  [ADR-0023](./adr/0023-web-probes.md)).
- **Calls.** The api, at `GARAM_API_URL`, for `/api/*` with the `/api`
  segment dropped (`proxy.ts:18-21`), and, in `/console`, the
  backend's `/v1/me` to verify a session (`proxy.ts:24-30`); a visitor
  without a session signs it in as the issuer's `web` client
  `console`, and its server reads the issuer's discovery document, key
  set and token endpoint at `GARAM_API_URL` (`src/lib/oidc.ts`, garam
  ADR-0340).
- **Before start.** Nothing is read: the probes read nothing of the api
  ([ADR-0023](./adr/0023-web-probes.md)). The local stack starts it
  after the api is healthy (`deploy/local/docker-compose.yml:208-210`),
  which is that stack's choice.
- **Stop.** Not established; see §Not established.

## garam/site

`garam/site` is the landing page and the way in (ADR-0131), the same
image shape on port 3000.

| Setting | Required | If unset |
|---|---|---|
| `GARAM_API_URL` | yes | as the console (`env.ts:9-12`) |
| `GARAM_CONSOLE_URL` | yes | as the console (`env.ts:17-20`) |
| `GARAM_RELEASES_URL` | no | the download page says it cannot read the release list |
| `GARAM_SIGNING_KEY_FINGERPRINT` | no | the download page links garamsh/mvmd#952 instead of a value |
| `GARAM_APPLE_TEAM_ID` | no | `/.well-known/apple-app-site-association` answers 404, and an iPhone does not offer the site's passwords to the app (ADR-0452) |
| `GARAM_ANDROID_CERT_SHA256` | no | `/.well-known/assetlinks.json` answers 404, and an Android phone does not offer the site's passwords to the app; comma-separated SHA-256 fingerprints |
| `GARAM_HELP_PAGE` | no | off: `/help` and `/help/ko` answer 404 and `sitemap.xml` leaves them out |

- **Files.** None. **Listener.** One, port 3000, HTTP, plaintext.
- **Probes.** As the console (`src/app/healthz/route.ts`,
  `src/app/readyz/route.ts`).
- **Calls.** The api at `GARAM_API_URL` for `/api/*`
  (`proxy.ts:21-26`); it redirects `/console/*` and `/device` to
  `GARAM_CONSOLE_URL` (`proxy.ts:27-29,34`).
- **Before start.** Nothing is read; the local stack starts it after the
  api is healthy (`deploy/local/docker-compose.yml:234-236`), which is
  that stack's choice. **Stop.** Not established.

## garam/policy: serve and migrate

`policy serve` serves the policy contract over gRPC and HTTP on one
TLS listener (`policy/crates/server/src/lib.rs:106-138`). Commands:
`serve`, `migrate`, `probe <url>` (`main.rs:11-17`).

**Settings, `serve`, 7**, all required, an unset one refusing start with
"`<name>` is not set" (`config.rs:36-48`):

- `POLICY_ADDR`, the listener address; no default.
- `POLICY_HEALTH_ADDR`, the probe address; no default.
- `POLICY_DATABASE_URL`, its own database (`config.rs:9-11`).
- `POLICY_TOKEN_ISSUER`, the `iss` a caller's token must name.
- `POLICY_TOKEN_ISSUER_FETCH_URL`, optional: where the discovery
  document is fetched when the issuer's name is not an address the
  service can dial (a development stack's). The issuer, the fetch URL
  and the `jwks_uri` are https, or http on `localhost`, `127.0.0.1`,
  `::1` or a `.localhost` name alone.
- `POLICY_TOKEN_ISSUER_CA_FILE`, optional: the CA the issuer's https
  certificate chains to; unset, the system's CAs are trusted. The keys
  come from the `jwks_uri` of the issuer's discovery document, fetched
  at start and again for a `kid` the cache lacks, at most once a
  minute.
- `POLICY_TLS_CERT_FILE` and `POLICY_TLS_KEY_FILE`, the listener's pair.

**Files, three.**

- `POLICY_TOKEN_ISSUER_CA_FILE`: public; read once at start; PEM
  certificates only.
- `POLICY_TLS_CERT_FILE`: public; read once at start
  (`tls.rs:159-176`).
- `POLICY_TLS_KEY_FILE`: owner-only and the process's uid, checked on
  the file's metadata before it is read; read once at start, so
  rotation needs a restart (`tls.rs:159-190`).

**Listeners, 2.** `POLICY_ADDR`: gRPC and the HTTP binding, one TLS
listener (rustls with ring), ALPN `h2` and `http/1.1`; there is no
plaintext path (`lib.rs:106-109,130`, `tls.rs:10-25`). Callers: garam
as `platform`, and codehub as a scoped caller, each told by
the token's `sub` (`caller.rs:35-70`); any other `sub` is denied.
One is named by a setting, garam's `serve api`
(`GARAM_POLICY_ADDR`); codehub is named by none and is §codehub as a
caller.
`POLICY_HEALTH_ADDR`: HTTP, plaintext,
`/healthz`, `/readyz` and `/metrics` (the denials lost, omitted and
queued, in the Prometheus text format), a credential riding none of
them (`probes.rs`).

**Probes.** `/healthz` answers 200 and reads nothing; `/readyz` answers
200 while `SELECT 1` succeeds within 2s and 503 otherwise
(`probes.rs:13-34`).

**Stop.** SIGTERM or SIGINT resolve the shutdown, which stops the
contract listener gracefully (`main.rs:44-59`, `lib.rs:133`). How long
it waits for work in flight, and the exit code on stop, are not
established.

**Before start.** `policy migrate` complete against
`POLICY_DATABASE_URL`; `policy serve` applies none (`lib.rs:75-82`).
Whether it checks that the schema is current is not established.

**Calls.** PostgreSQL (`POLICY_DATABASE_URL`). No setting names
another process or a store (`config.rs:36-48`). It holds no `LISTEN`
(§Databases).

**`policy migrate`.** One setting: `POLICY_DATABASE_URL`
(`main.rs:35-40`, `config.rs:9-11`). It applies the two migrations
under `policy/migrations/` that are compiled into the binary (four
files, an up and a down each), each in a transaction under an
advisory lock, refuses a database an earlier run left dirty, and listens
on nothing (`lib.rs:84-92`).

## Public names

The names a deployment must give, with what sits behind each and what
must agree with it. A name is a host a person or a process opens. The
chart's README §Exposure is the cluster owner's says which of them
leave the cluster.

| Name | Behind it | What must agree with it |
|---|---|---|
| The site | `garam/site`, port 3000, behind a TLS-terminating proxy; `/api/*` reaches the api | `GARAM_SITE_URL` on the console; `GOOGLE_REDIRECT_URL` where Google sign-in is on |
| The console | `garam/console`, port 3000; `/api/*` reaches the api | `GARAM_CONSOLE_URL` on the site and the console; the `console` client's redirect URI `<console>/auth/callback` in `GARAM_IDENTITY_CLIENTS` |
| The machine listener | `serve machine`, port 8443, TLS terminated by the process | `GARAM_MACHINE_ISSUER`, an https origin with no path and no trailing slash; the certificate named by `GARAM_MACHINE_TLS_CERT_FILE` and the root in `GARAM_MACHINE_SERVER_ROOT_FILE` |
| The identity issuer | `serve api` and `serve machine` serving the issuer's four operations | `GARAM_IDENTITY_ISSUER`, exactly `https://<host>/api`, lowercase host, no empty port, no trailing slash, or `http` for a `localhost` or `.localhost` host (`platform/internal/identity/issuer.go`); the site's origin with `/api`, where the browser reaches the authorization endpoint; and `GARAM_POLICY_TOKEN_ISSUER`, which where both are set must equal it, as must the policy service's `POLICY_TOKEN_ISSUER` ([deployment-contract.md](./deployment-contract.md) §The identity issuer is off until it is named) |
| The token endpoint | `serve machine`'s `/oauth/token` | `GARAM_MACHINE_TOKEN_URL`, an absolute https URL that ends `/oauth/token` where the service-keys file or the JWKS URLs are set (`identity.go:110-121`, `platform/internal/operator/assertion.go:118-137`); the introspection address an assertion names is this value with `/oauth/token` replaced ([deployment-contract.md](./deployment-contract.md) §The identity issuer is off until it is named) |

- The browser API's root, without a prefix, is the web apps'
  `GARAM_API_URL`; it is internal and need not be a public name.
- The identity issuer's `/api` sits on the site's host or the
  console's: both web apps proxy `/api/*` to the api
  (`site-web/src/proxy.ts:21-26`, `platform-web/src/proxy.ts:41-43`),
  so the choice is the deployment's. garam recommends the site's,
  because the CLI's default origin is the site's: the CLI signs in at
  `https://garam.sh` where nothing names another
  (`lib/session/session.go:16-18`), and
  [ADR-0131](./adr/0131-the-session-cookie-is-host-only-and-the-site-hands-a-sign-in-to-another-app-by-a-one-time-code.md) puts sign-in at that host. The
  name stays one for the deployment's life: `GARAM_IDENTITY_ISSUER`
  is the `iss` of every token the issuer has signed, and the policy
  service's `POLICY_TOKEN_ISSUER` must equal it.
- The policy service's address is internal to garam:
  `GARAM_POLICY_ADDR` names the listener, which presents a certificate
  `GARAM_POLICY_CA_FILE` trusts. codehub is a second caller, and
  whether its name for that listener is inside the deployment's network
  is the deployment's; see §codehub as a caller.

## codehub as a caller

codehub is a service garam does not deploy. It acts in an organization
as `grn:<org>/iam/installation/codehub`
([machine-identity.md](./machine-identity.md) §codehub's principal). It
may run beside garam or apart from it, so this section states what
codehub must reach and leaves where it runs to the deployment. codehub
has three places to reach, each served by a process above:

| What codehub reaches | Served by | Credential codehub brings | Must the name be reachable from outside the deployment's network |
|---|---|---|---|
| The policy service's listener, `POLICY_ADDR`: gRPC and the HTTP binding's evaluations and entity feed | `policy serve` | an issuer token for the `policy` audience; any other `sub` than `platform` or `codehub` is denied (`policy/crates/server/src/caller.rs:35-70`) | where codehub runs apart from the deployment's network, yes; where it runs beside it, no |
| The token endpoint, `/oauth/token`, and introspection, `/oauth/introspect`, on the machine listener | `serve machine` | a `private_key_jwt` assertion signed with codehub's key | the same |
| The issuer's discovery and JWKS, on the browser-facing listener at `GARAM_IDENTITY_ISSUER` | `serve api` | none; answered without a credential | the same; the issuer's name is a public name already (§Public names) |

- **Policy service.** `POLICY_ADDR` answers codehub as it answers
  garam, on one TLS listener with no plaintext path
  (`policy/README.md` §Callers, §AuthZEN binding;
  [ADR-0149](./adr/0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md)).
  The HTTP routes are `POST /access/v1/evaluation`,
  `POST /access/v1/evaluations`,
  `GET /.well-known/authzen-configuration` and
  `POST /garam/policy/v1/entity-changes`
  (`policy/crates/server/src/http.rs:26-29`). codehub's `sub` is
  `grn:<org>/iam/installation/codehub`, bound to that organization,
  which may not be `root`. The certificate the listener presents is the
  pair named by `POLICY_TLS_CERT_FILE`; codehub must trust it, and where
  it runs apart the certificate must name the host codehub reaches. The
  metadata names its endpoints under the host the client reached, and a
  request naming no host is a 400 (`policy/README.md` §AuthZEN binding).
  The policy-side support is built at this commit
  (`policy/schema/codehub.cedarschema`, `policy/README.md:68`);
  `machine-identity.md` §codehub's principal and the body of ADR-0149
  still call it unbuilt, and the source is followed here.
- **Token endpoint and introspection.** codehub asks the machine
  listener's `/oauth/token` with its installation's GRN as `client_id`
  and `audience` `policy`, and its assertion's `aud` is the endpoint's
  own URL or `GARAM_IDENTITY_ISSUER`
  (`platform/internal/operator/assertion.go:169-170,233-256`). The
  exchange answers only where codehub's JWKS URL
  (`GARAM_IDENTITY_SERVICE_JWKS_URLS`) or
  `GARAM_IDENTITY_SERVICE_KEYS_FILE` holds a key for the name `codehub`, at most two, RS256; with none, no codehub
  installation authenticates. Introspection answers for tokens issued
  for the `codehub` audience and reads a `policy` one as inactive. Both
  are on the machine listener, whose certificate codehub must trust
  (`GARAM_MACHINE_SERVER_ROOT_FILE` is the root garam names for it).
- **Discovery and JWKS.** `<issuer>/.well-known/openid-configuration`
  and `<issuer>/oauth/jwks` need no credential
  ([api-surface.md](./api-surface.md) §The issuer's endpoints). They
  exist only where `GARAM_IDENTITY_ISSUER` and
  `GARAM_POLICY_SIGNING_KEY_FILE` are both set.
- **Unbuilt**, per [machine-identity.md](./machine-identity.md)
  §codehub's principal: codehub's adapter, outbox and runner, an
  authorization-code flow for codehub, and the chart rendering the
  issuer's settings (`deploy/charts/garam/README.md:348-349`). A
  deployment sets `GARAM_IDENTITY_ISSUER` and
  `GARAM_IDENTITY_SERVICE_KEYS_FILE` itself until the chart does.

## Databases

Two PostgreSQL databases, one per owner, each with a role that owns
its objects:

| Database | Setting | Read by | Migrated by |
|---|---|---|---|
| garam's | `GARAM_DATABASE_URL` | `serve api`, `serve machine`, `garam migrate` | `garam migrate` |
| the policy service's | `POLICY_DATABASE_URL` | `policy serve`, `policy migrate` | `policy migrate` |

- Version: PostgreSQL 17, and 17.11 in the local stack
  (`deploy/local/docker-compose.yml:24`). No migration of either
  creates an extension: a search of `platform/migrations`
  and `policy/migrations` for `CREATE EXTENSION`
  found nothing.
- **Session connections.** `LISTEN` holds a connection for the life of
  the process: `serve api`
  (`platform/internal/watch/postgres/postgres_relay.go:152`), on
  garam's database. `pg_notify` is called by `serve api`
  (`postgres_relay.go:76,101`). A pooler that does not keep a
  session for the connection breaks the listeners; whether it does is
  the pooler's. No other process in the four listens.
- The roles' privileges beyond those the migrations need are not
  established, and the connection options a URL carries are the
  deployment's: `deploy/charts/garam/README.md` §Values a deployment
  must supply names where the chart takes them.

## Secrets and key material

Named, with the process that reads each. No value is in this document
and no value is to be copied into one. The chart's README §Key material
and secrets is authoritative for how each arrives; the key-file rule is
[deployment-contract.md](./deployment-contract.md) §What the binary
enforces about key material.

| Name | Read by | Kind |
|---|---|---|
| `GARAM_DATABASE_URL` | the four `garam` commands | a URL that may carry a password |
| `POLICY_DATABASE_URL` | `policy serve`, `policy migrate` | the same |
| `GOOGLE_CLIENT_SECRET` | `serve api` | environment |
| `APPLE_PRIVATE_KEY_FILE` | `serve api` | owner-only PKCS#8 P-256 PEM (Apple's `.p8`) |
| `GARAM_CA_KEY_FILE` | `serve machine` | owner-only hex file |
| `GARAM_COWORK_DEV_KEY_FILE` | `serve api`, `serve machine`, in development alone | owner-only hex file |
| `GARAM_COWORK_S3_ACCESS_KEY_FILE`, `GARAM_COWORK_S3_SECRET_KEY_FILE` | `serve api` | owner-only files |
| `GARAM_MACHINE_TLS_KEY_FILE` | `serve machine` | owner-only file |
| `GARAM_POLICY_SIGNING_KEY_FILE` | `serve api`, `serve machine` | owner-only RSA PEM |
| `GARAM_TRANSIT_TOKEN_FILE` | `serve api`, `serve machine`, each its own | owner-only file |
| `GARAM_TRANSIT_IDENTITY_FILE` | `serve api`, `serve machine`, each its own | file its owner and group alone may read |
| `GARAM_SPIFFE_KEY_FILE` | `serve api`, `serve machine` | owner-only PEM key of the process's X.509-SVID, re-read at each handshake (ADR-0347) |
| `POLICY_TLS_KEY_FILE` | `policy serve` | owner-only file |

The public files, which need no owner-only mode, are the machine
certificate and server root, the two CA files for the policy service,
the Transit CA, `GARAM_IDENTITY_SERVICE_KEYS_FILE` and
`POLICY_TOKEN_ISSUER_CA_FILE`.

**Unbuilt: an SVID for each program.**
[ADR-0337](./adr/0337-programs-inside-our-servers-authenticate-each-other-by-spiffe-mutual-tls-and-callers-outside-keep-their-keys-and-short-tokens.md)
has `serve api`, `serve machine`, `policy serve` and codehub
authenticate each other by mutual TLS with SPIFFE X.509-SVIDs, so a
deployment is to give each its own service account, an owner-only key
and certificate from cert-manager, and the trust bundle from
trust-manager, and the platform's token to the policy service,
`GARAM_POLICY_CA_FILE` and codehub's key in
`GARAM_IDENTITY_SERVICE_KEYS_FILE` go. No process reads any of it yet;
[machine-identity.md](./machine-identity.md) §Programs inside our
servers holds the target. The first of these connections is built:
`serve api` reaches `serve machine`'s live-channel relay over it
(ADR-0347), from `GARAM_SPIFFE_*` and `GARAM_LIVE_RELAY_PEER`, which
the chart renders from `liveChannel`.

## Cowork root key

What the operator does in OpenBao for `serve api`, once, before the
release that seals the Cowork (ADR-0379). garam creates, configures and
deletes nothing there. The names below are an example, an OpenBao
namespace `garam`, a Kubernetes auth method at `kubernetes` and an api
pod in the Kubernetes namespace `garam` under the service account
`garam-api`; each is a value of the chart. An OpenBao without namespaces
leaves the first line out, and `api.transit.namespace` empty.

```sh
export BAO_NAMESPACE=garam
```

1. **The key**, on the Transit mount `transit`:

   ```sh
   bao write -f transit/keys/cowork-root type=aes256-gcm96
   ```

   It is not exportable and `deletion_allowed` stays false. **Every page
   is lost with it**, so the next step comes before any deploy.
2. **A snapshot of OpenBao that holds the key**, stored where OpenBao's
   backups go, taken by an operator of the root namespace:

   ```sh
   BAO_NAMESPACE= bao operator raft snapshot save openbao.snap
   ```

   That is for OpenBao on its raft storage; another storage's own backup
   takes its place. The key made in step 1 is in no earlier one, and
   `serve api` wraps space keys under it as soon as it starts.
3. **The policy**, named `garam-cowork`, exactly:

   ```hcl
   path "transit/encrypt/cowork-root" {
     capabilities = ["update"]
   }

   path "transit/decrypt/cowork-root" {
     capabilities = ["update"]
   }

   path "transit/rewrap/cowork-root" {
     capabilities = ["update"]
   }
   ```

   `platform/tests/integration/cowork_sealing_test.go` runs garam under
   a token that holds these three, logged in to within a namespace.
4. **The role** that binds the api pod's service account to the policy:

   ```sh
   bao write auth/kubernetes/role/garam-api \
     bound_service_account_names=garam-api \
     bound_service_account_namespaces=garam \
     audience=openbao \
     token_policies=garam-cowork \
     token_ttl=1h
   ```

   `audience` is `api.transit.identityAudience`: the projected token
   names it alone, so a role without it refuses the login. For the same
   reason OpenBao reviews the token with an identity of its own that may
   create a `TokenReview`, and not with garam's token. OpenBao's
   `default` policy, which a role grants unless told not to, lets garam
   renew its token; without it each hour ends in a login. The service
   account is the api's own. Where `api.serviceAccount.name` is empty
   the pod runs as the namespace's `default`, and the role would admit
   every pod that does. `serve machine` has a role of its own,
   `garam-machine-cowork`, bound to its own service account in the same way,
   with a policy that holds the first two paths above and not
   `rewrap`, which only `garam cowork` calls.
5. **The chart's values**, then the deploy:

   ```yaml
   api:
     serviceAccount:
       name: garam-api
       create: true
     recreate: true
     coworkSealing: false
     transit:
       address: https://openbao-active.openbao.svc.cluster.local:8200
       namespace: garam
       mount: transit
       coworkKey: cowork-root
       caSecretName: garam-openbao-ca
       authMount: kubernetes
       authRole: garam-api
   machine:
     serviceAccount:
       name: garam-machine
       create: true
     transit:
       address: https://openbao-active.openbao.svc.cluster.local:8200
       namespace: garam
       mount: transit
       coworkKey: cowork-root
       caSecretName: garam-openbao-ca
       identityFile: /run/garam/openbao/token
       authMount: kubernetes
       authRole: garam-machine-cowork
   ```

   `caSecretName` is a Secret with OpenBao's CA under `ca.crt`, and the
   certificate names the address's host. **`recreate: true` is what
   makes this deploy safe**: every api pod of the older release stops
   before the first new one starts, so the api is away for a short
   while. The migration runs before that, over the older pods, and
   changes nothing they read. A deployment that does not use the value
   scales the api to 0, waits until no api pod is left, and only then
   deploys. What an older pod does beside a new one is below.
6. **The sealing, last.** Once no api pod of the older release is left
   and the new ones are ready, set `api.coworkSealing: true`, take
   `api.recreate` out, and deploy again; that deploy rolls. Until then
   the rows written before this release stay in plaintext, as
   `garam_cowork_unsealed_rows` and `garam cowork status` show: the
   value is false unless set, so a deployment that forgets it loses
   nothing and is not finished.

**An older api pod beside a new one** does harm the database does not
stop, which is why the two never run together. What a new pod writes is
sealed from its first minute, and over a sealed row an older pod:

- has a change to a title, a body, values, a sheet, a file or a shared
  copy, and the folding of a page's edits, refused by the database, and
  answers an error. PostgreSQL logs the refused row, and with it the
  beginning of the title in plaintext;
- is **not** stopped from moving, trashing or restoring a page. Each
  adds an empty version in plaintext to the page's history and makes the
  page's counted bytes wrong;
- is **not** stopped from taking a meeting's due wake, which it deletes
  without waking anyone;
- shows the page empty, or answers an error.

A row an older pod adds, a page, a comment or an edit, is in plaintext
until step 6.

A deployment with its own way to write a token sets
`api.transit.identityFile: ""` and `api.transit.tokenFile` instead. That
file is owner-only and owned by the process's uid, and what writes it
renews it.

**Rotating.** The root key is rotated in OpenBao by an operator, whose
own token allows it, and garam's keys are then wrapped again. The
snapshot comes between the two: a key wrapped under a version that no
snapshot holds is lost with OpenBao. A one-off Job with the api pod's
image, settings, mounts and service account runs each `garam` command
here:

```sh
bao write -f transit/keys/cowork-root/rotate
BAO_NAMESPACE= bao operator raft snapshot save openbao.snap
garam cowork rewrap
```

Once `rewrap` ends, `min_decryption_version` may be raised to the new
version. `garam cowork rotate` gives every space a new key instead, or
one space with `--owner <GRN>`; `serve api` seals the rows again and
deletes the old keys, and `garam cowork status` shows how far it is.

While a deployment is gone back to a release that has no
`bot_chat_works` and `bot_chat_steps` (before migration 000222), or no
`bot_work_names` (before migration 000227), no space key is rotated:
that release seals none of their rows again and deletes the old key,
after which what they hold does not open.

While a deployment is gone back to a release that has no
`org_skill_versions` (before migration 000230), no space key is rotated
either: that release seals none of its rows again, and the database
refuses to delete the key they are under. The same holds of a release
that has no `tasks` (before migration 000254).

**A key that does not open.** `garam cowork status` ends its line with
`does not open: data_loss`, and `serve api` logs `the sealing goes past
an owner` with the GRN. That owner's pages answer an error and its rows
stay as they are; every other owner's go on. A meeting's due wake under
it stays too, tried again every 30 seconds, with `the meetings' wakes go
past an owner` in the log. `rewrap` leaves the key as
it was, names it, and ends with an error. The row's `wrapped` is put
back from a database backup, or the root key's version it names from a
snapshot.

**After the release.** `garam cowork status` prints 0 rows for every
table once the sealing is on and has reached the rows written before it,
as the metric `garam_cowork_unsealed_rows` does. Their plaintext stays
in PostgreSQL's dead tuples until `VACUUM FULL` or a repack of the
`cowork_` tables, and in the write-ahead log and the backups until those
expire.

**Checking.** `garam cowork check` opens every sealed row and prints, by
table, how many rows there are, how many are in plaintext and how many
do not open, and ends with an error where there is any of the last two.
It holds no row and shows no text, so it runs beside `serve api`. The
line `garam cowork check --count` printed before an upgrade, given to
`--before`, has it end with an error where a table of messages, a chat's
or a mail's, holds fewer rows than it did. `garam cowork seal` makes the
pass of the sealing without serving, for a check before anybody is
served.

**Messages.** What people and bots write to one another is under the same
keys ([ADR-0425](./adr/0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)),
and `serve machine` opens it as `serve api` does. A release from before
migration 000233 reads a sealed message as an empty one and hands it to
its bot so, which nothing in the database stops. So the two never run
together, and both processes, not the api alone, are at 0 before the
migration and before the way back. Where the pass is to be checked
before anybody is served, one-off Jobs of the new release run, in this
order, `garam cowork check --count`, `garam migrate`, `garam cowork
seal` and `garam cowork check --before '<the line>'`. `garam cowork
unseal --messages` writes back the messages alone and leaves the pages
sealed. `make -C platform rehearse-messages BEFORE=<release>` goes that
way and back over a made-up database.

**What bots are told and the words of orders.** What a bot in a seat and a
registered bot are told to be and do, what is declared for a cluster's
bot, an order's request, messages and result, and the text of an item of a
maker's board are under the same keys
([ADR-0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
decision 14), an order's under that of who placed it, or of its maker once
they are gone ([ADR-0480](./adr/0480-an-orders-words-stay-with-its-maker-as-who-placed-it-is-erased-and-every-copy-of-a-sealed-word-is-sealed.md)).
They are written sealed only while `GARAM_SEAL_WORDS` is `true`. In this
order:

1. Deploy a release that knows migration 000294, with the setting off. It
   rolls: what it writes, the release before it reads.
2. Once no pod is left of a release that does not know that migration, set
   `api.sealWords: true` and deploy again. A release may have the setting
   and not know it, and reads no sealed order. That deploy rolls too, as both read both forms.
   `garam cowork status` counts the rows that are still in plaintext.

Where a pod of such an earlier release did run beside sealed rows, look at the
terms that were accepted meanwhile. Such a pod takes sealed instructions
for empty ones and writes the new version's number over the bot's older
text, which the database does not refuse:

```sql
SELECT at, seat_grn, bot_grn, version FROM bot_seat_moves
WHERE what IN ('accepted', 'terms_accepted') AND at >= '<when the setting was on>';
```

Write the terms of each such seat once more as they are, and its owner
accepts them; a member's own application is made anew.

The rows written before stay in plaintext: no release moves them, and they
are deleted or written anew before garam's first full release. To go back to a release that does not know migration 000294, set it
off and deploy, scale both processes to 0, run `garam cowork unseal --words` to
its end, and go on from step 3 below: 000279 and 000293 refuse while such
a row is sealed. `helm rollback` comes after that, never before. An older
pod beside a sealed row reads it as missing: a bot is handed no
instructions, and an order says nothing.

`garam account-deletion restore` takes the `GARAM_TRANSIT_*` settings and
`GARAM_SEAL_WORDS` as the api has them once an order is sealed: an account
that it erases and an organization that it deletes again leave the orders
they placed to the makers, sealed under the makers' keys. Without them it
ends with an error at such an organization or account.

**What does not open.** The log says `a sealed text does not open` with its
column and its row. A list goes on without the text, a file of the
organization names it as left out, and what reads the one answers an
error. An order is the exception: what it asks for, its result or a
message that does not open is an empty text in an answer that is no error,
in a list and alone, and its maker delivers it all the same. A connector that asks for every declaration of its instance gets
an error as long as one of them does not open, since it takes down what is
left out. What it already runs goes on. To mend a declaration:

1. Its last change holds the same sealed object for 30 days. Take it
   from there:

   ```sql
   UPDATE bot_declarations d SET object = c.object, object_sealed = c.object_sealed, key_version = c.key_version
   FROM bot_declaration_changes c
   WHERE c.instance_grn = d.instance_grn AND c.declaration_id = d.id AND c.generation = d.generation
     AND c.op = 'apply' AND d.id = '<declaration>';
   ```

2. Where that does not open either, take the row's `object`,
   `object_sealed` and `key_version` from a backup in which it opens.
3. With neither, delete the declaration and declare the bot under another
   identifier. A deletion reads no object, and the bot's memory goes with
   it.

While it does not open, a change of what the organization's bots reach
goes to every other bot, and to this one once it is mended and declared
again.

**A space key that does not open** is logged as `a space key does not
open`, with its owner. Where it is that of who placed an order, their
account or organization is deleted all the same: nobody could read the
words under it, and they go. Where it is the maker's, the deletion of who
placed the order ends with an error that names the maker, and is done
once the key opens or has a newer version:

1. Take `wrapped` of the owner's rows in `cowork_space_keys` from a backup
   in which it opens, by `owner_grn` and `version`.
2. Where none has it, `garam cowork rotate --owner <GRN>` makes a new
   version. What is written from then on opens, and what is under the
   broken one stays lost.
3. Run the deletion again. The erasing of an account runs again by itself.

**Going back a release.** No older pod starts before the last row is in
plaintext. In this order:

1. Scale `serve api` and `serve machine` to 0 (`kubectl -n garam scale
   deploy garam-api garam-machine --replicas=0`, with whatever would
   scale them back paused), and wait until no pod of either is left. One
   that runs seals what it writes.
2. Run `garam cowork unseal` to its end. It ends with an error while a
   row is left sealed, one another transaction held for its whole run
   among them; run it again then, and do not go on before it succeeds.
3. Take the schema back to the last migration the older release ships.
   `garam migrate` only goes up, so an operator runs golang-migrate's
   own tool: `migrate -path platform/migrations -database <url> goto
   <version>`. 000186 and 000233 refuse while a row of theirs is sealed.
4. Start the older release.

### The machine listener's part of it

`serve machine` seals and opens what people and bots write to bots, and
the words of a bot's work (ADR-0418), under the organizations' space
keys, so it does not start without `machine.transit.coworkKey`, the key
`serve api` names. Its role holds a policy, beside the signing one where
Transit signs, of exactly:

```hcl
path "transit/encrypt/cowork-root" {
  capabilities = ["update"]
}

path "transit/decrypt/cowork-root" {
  capabilities = ["update"]
}
```

`encrypt` wraps the first space key of an organization that has none,
and `decrypt` opens one. The policy is over the whole key: Transit
cannot hold a caller to the keys of messages and conversations, so what
keeps the listener to those is its code, which derives no key of a page.
Its chart values are `machine.transit`'s `address`, `mount`, the CA and
the token, with `coworkKey: cowork-root`; with `signingKey` empty the
message signing keys stay under the key file.

## Cowork file store

`serve api` keeps the files of the Cowork there, sealed (ADR-0385, and
garam's ADR 0387). It reaches the store once at start and logs what it
answered. All of it is optional: without it no new file is taken, one
the store holds already answers 503 `cowork.files_unavailable`, and the
rest of the Cowork is untouched.

- **An S3-compatible store**: its endpoint, region, a bucket of garam's
  own with a key prefix, and a credential limited to putting, getting,
  deleting and listing objects under it. The bucket is private, with no
  public address and no lifecycle rule that deletes. garam makes no
  bucket. It is addressed by path, and a checksum is sent only where an
  operation requires one. The port's tests run against RustFS 1.1.0.
- **A backup of the bucket** beside the database's, since neither
  restores a file alone. It runs after the database's backup has ended,
  so that it holds the objects that backup names, and keeps deleted
  objects at least as long as the database's backups are kept.
- **Time to clear.** Every `serve api` process deletes once a minute the
  uploads that lapsed and the objects that are due, seven days after
  their file. While the store does not answer they stay counted against
  their organization.
- **The order.** The store is set once every `serve api` process is of
  this release: one from before it says a file in the store is missing.
- **Going back.** The release before runs beside the tables of 000194,
  and a key a file needs is kept from it by a foreign key. Its sealing
  then logs `the sealing goes past an owner` for a rotated key until the
  newer release has sealed the files again. 000194 is taken back only
  while the store holds nothing, and neither is any migration before it.
  `garam cowork unseal` leaves the files as they are.

## The email of bots

**Built: the domains.** Where `api.emailDomains` sets a region and a
credential, `serve api` tells the mail service of the domains
organizations connect. The service is Amazon SES, and the credential is
allowed to create, tag, read and delete an email identity there and
nothing else. It is used in an account or a region of its own, and where
that holds identities the deployment sends from, its policy denies them
by name.

Before a deployment opens this to organizations, on a real account:

- [ ] A name whose records are not written ends as failed, and about
      when (the service says it looks for 72 hours).
- [ ] A failed name that is deleted and made again is looked for anew,
      and what its signing records are then.
- [ ] Creating an identity with a tag needs no permission beside the four
      named above, and reading it answers the tag.
- [ ] A verified name whose records are taken away stops being answered
      as verified, and when.

**Changing the region or the account** leaves every connected name at the
old one: garam asks the new one and is answered that it has no such name,
which each sweep logs. Nothing is made again by itself. Before the change,
have the organizations disconnect, or delete the old identities by hand
after it; after it, each organization connects its domain again and
writes the new records.

**Receiving is built**, and `serve api` takes email once these eight are
set, which the chart does from `api.botEmail.receive`:

| Variable | What it is |
|---|---|
| `GARAM_EMAIL_IN_QUEUE_URL` | the queue of the mail service's announcements |
| `GARAM_EMAIL_IN_REGION` | the region of the queue and the bucket |
| `GARAM_EMAIL_IN_TOPIC` | the SNS topic whose signature an announcement has to bear |
| `GARAM_EMAIL_IN_S3_ENDPOINT`, `GARAM_EMAIL_IN_BUCKET`, `GARAM_EMAIL_IN_PREFIX` | where the raw email waits |
| `GARAM_EMAIL_IN_ACCESS_KEY_FILE`, `GARAM_EMAIL_IN_SECRET_KEY_FILE` | one credential for the queue and the bucket |

- **The bucket is its own and the queue too.** Both are private and are
  reached by a credential that receives and deletes there and does
  nothing else. Both delete what was never taken after 14 days, so an
  email that was set aside and not retried by then is gone. The bucket
  encrypts what it keeps and keeps no former version. The queue is given
  whole announcements and not raw messages, so that their signature can
  be checked.
- **A resolver** that answers TXT records of any domain, for DKIM.
- **Memory.** Four emails are read at once (ADR-0490), and one of the
  largest can take about 400 MiB. Give a replica 2 GiB above what it
  uses without email.
- Attachments are kept in the Cowork file store. Without one, an email
  keeps its text and says its attachments were not kept.
- `GARAM_EMAIL_IN_ADDRESS_HOURLY`, `GARAM_EMAIL_IN_ORG_HOURLY` and
  `GARAM_EMAIL_STORAGE_PERCENT` move the bounds: 200, 1000 and 20.
- **Alarms** on the age of the oldest message in the queue, on
  `garam_email_set_aside_total` and on
  `garam_email_unfit_announcements_total`, which counts announcements
  that do not fit the topic, bucket or prefix that are set.

**Sending is built**, and `serve api` sends once these are set, which the
chart does from `api.botEmail.send`:

| Variable | What it is |
|---|---|
| `GARAM_EMAIL_OUT_SMTP_HOST`, `GARAM_EMAIL_OUT_SMTP_PORT` | where bots' email is handed over; the port is 587 |
| `GARAM_EMAIL_OUT_SMTP_USERNAME`, `GARAM_EMAIL_OUT_SMTP_PASSWORD_FILE` | its credential |
| `GARAM_EMAIL_OUT_TAG_HEADER`, `GARAM_EMAIL_OUT_DIVISION_HEADER`, `GARAM_EMAIL_OUT_HEADERS` | the headers the service reads a send's ID, its organization and its settings from |
| `GARAM_EMAIL_OUT_EVENT_TOPICS` | the SNS topics whose signature an announcement of a bounce or a report has to bear, comma separated |
| `GARAM_EMAIL_SEND_DAILY` | required: what the service lets the deployment send in a day |
| `GARAM_EMAIL_SEND_BOT_DAILY`, `GARAM_EMAIL_SEND_ORG_DAILY` | a bot's and an organization's: 50 and 200 |
| `GARAM_EMAIL_STOP_RETURNS`, `GARAM_EMAIL_STOP_REPORTS` | the bounces and reports that stop an organization: 5 and 2 |

- **Its credential sends and does nothing else**, and is not the one of
  invitations. The invitations' credential is limited to a From on
  garam's own domain, so that it cannot write as a company.
- **A mail service that keeps each organization's standing apart**, where
  it has such a division, and whose own list of closed addresses for the
  whole account is off.
- **Its events** are announced to `POST /mail/sns` by a topic that
  is named above. Without one, nothing is taken back and nothing stops
  by itself.
- **Alarms** on `garam_email_sends{state="unclear"}`, on `waiting` that
  only grows, and on `garam_email_returns_total`.

## Garam staff access

Garam's staff read what an organization's owner allows them, until the
day the owner said, by the routes of
[organizations.md](./organizations.md) ([ADR-0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)).
An operator sets `GARAM_STAFF_READERS`, the GRNs of the accounts that are
staff with commas between them, only where each of these holds. The chart
sets it from `api.staffReaders`. With none set neither the routes staff
read by nor an owner's exist, and no screen has any of it.

Who is taken off the setting is refused once every api runs with the new
one. Where it has to be sooner, their sessions are ended. A member of
staff is told before they are named that a line of what they read, with
the name they went by, outlives their account.

- [ ] Only the server's own identity may have the root key open
      something. No person's identity and no other program's may.
- [ ] No person's identity may write to garam's database or to the policy
      service's, nor act as the role that owns their objects. A repair by
      hand is a change another person approved, run as a job.
- [ ] The same holds for the keys garam signs tokens with, the settings
      of the sign-in providers, and the mail service that carries the
      codes to sign in.
- [ ] Who may change one of these, or run a program as the server, does
      so by a change another person approved.
- [ ] Every such change, every connection to either database that is not
      a server's own and every use of the root key is in a record that
      none of these people can alter. Somebody is named who looks at it.
- [ ] Every column ADR-0479 decision 14 names is sealed and no row is at
      key version 0. The server refuses to start otherwise. Copies of the
      database from before have expired, and the root key is in none.
- [ ] No log and no trace has a word of an organization's content. The
      databases write no row and no parameter into their logs
      (`log_error_verbosity` `terse`, `log_min_error_statement` `panic`,
      `log_statement` `none`, `log_min_duration_statement` `-1`).
- [ ] Who went through this list, and when, is written down. It is gone
      through again when one of these changes.

With the setting the api does not start unless `GARAM_SEAL_WORDS` is
`true` and no row is in plaintext, and `garam cowork unseal` is refused,
in any of its forms. That command reads the setting where it runs, so it
runs with the api's. No command of `garam` prints what an organization
wrote, and only `bootstrap-owner` and `account-deletion restore` give
anybody an owner. Downloading the company's data does not wait for this
list.

## Not established

Not guessed. Each is what the source read does not state; a deployment
that depends on one decides it and records it as decided.

- **Replica safety above one.** No leader election exists. For the
  three `serve` commands and the policy service the answer is
  [ADR-0178](./adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md),
  proposed and not built, summarized in
  [deployment-contract.md](./deployment-contract.md) §Replicas,
  spreading and rollout.
- **What a process does against a database not migrated.** No start-time
  version check was found in `platform/internal` outside
  `cli/migrate.go`; the policy service's was not searched
  for beyond the files cited.
- **What a process does when its database fails over or drops a
  connection.** Not read.
- **Worst-case time from start to ready**, for every process.
- **How the Next.js standalone server stops** on SIGTERM and how long it
  needs, for the console and the site; and what the web
  runtime writes to disk.
- **How long `policy serve` waits for work in flight on stop**, and its
  exit code.
- **A read-only root filesystem**, **resource requests and limits** and
  **a resource floor**, for any of the four: the answers in
  [deployment-contract.md](./deployment-contract.md) §Not established
  stand and nothing was measured for the policy service.
- **The PostgreSQL privileges** each migration and each serve process
  needs beyond creating and altering its own objects.
- **Where codehub runs**, beside garam or apart from it, and the
  address it reaches each of the three places in §codehub as a caller
  by. codehub is a caller the documents establish; its place is the
  deployment's. Its adapter, outbox and runner are unbuilt
  ([machine-identity.md](./machine-identity.md) §codehub's principal),
  so no setting of codehub's own is read here.
- **The file mode of the CA files** (`GARAM_POLICY_CA_FILE`,
  `GARAM_TRANSIT_CA_FILE`): none enforced in
  what was read.
- **Rotation of `GARAM_POLICY_CA_FILE` and the
  policy service's pair** is a restart, from the reads above; whether
  anything reloads them was not searched for.
