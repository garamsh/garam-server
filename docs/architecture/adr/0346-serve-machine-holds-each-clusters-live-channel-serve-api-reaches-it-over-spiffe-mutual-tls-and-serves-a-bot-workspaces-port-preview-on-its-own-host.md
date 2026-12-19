# ADR 0346: serve machine holds each cluster's live channel, serve api reaches it over SPIFFE mutual TLS, and serves a bot workspace's port preview on its own host

> Status: accepted
> Date: 2026-12-19

Drafted for garamsh/garam#3010. The spec is garam root ADR-0343
(garamsh/garam#3128): the four operations `listBotWorkspacePorts`,
`openBotWorkspacePort`, `closeBotWorkspacePort` and
`openBotWorkspacePortPreview`, and cluster-connection v1alpha2 CH-13
and CH-14. The channel itself is garam root ADR-0338.

## Context

- garam root ADR-0338 has a cluster's connector open one long HTTP/2
  connection to garam, the live channel, on which garam is the HTTP
  client and the connector the server (v1alpha2 CH-2). garam-server
  had no end of it: nothing accepted the channel and nothing sent a
  call on it.
- garam root ADR-0343 opens a port of a bot's workspace and previews
  it at `https://{port}-{sandbox}.preview.<host>/`. Every one of its
  calls goes to the connector on the channel of the record the bot is
  placed on; a preview is a session started by a one-time code at that
  host, rechecked at least each minute against `iam:bot.read`.
- The connector dials the machine listener, which `serve machine`
  terminates; the browser's calls arrive at `serve api`. The two are
  separate Deployments with separate replicas, so the replica asked
  is rarely the replica that holds the channel.
- ADR-0337 binds programs inside our servers to authenticate each
  other by mutual TLS with X.509-SVIDs and names the settings; no
  connection used it yet.

## Decision

1. **`serve machine` holds each record's channel.** The route
   `GET /cluster-connection/v1alpha2/clusters/self/channel` is a machine
   operation (migration 000161 gives it to the apps
   `garam-bot-connector` and `garam-default-cluster`), authenticated as
   v1alpha1's AUTH-2 and accepted with `v1alpha2.Accept`. A replica
   holds one channel per record; a newer one replaces the one it held,
   which takes no new call and is shut down within an hour (CH-3). The
   replica records itself as the holder in `live_channels` (record,
   relay origin, opened) while the channel is open, and removes the row
   only while it still names this replica, so a newer holder elsewhere
   is never forgotten. A stopping replica closes every channel it holds,
   so each connector opens it again elsewhere (CH-5).
2. **`serve api` sends a call through the holder's relay.** Each
   `serve machine` replica serves a relay at `https://<pod IP>:<port>`;
   `serve api` reads the holder from `live_channels` and sends the
   call there over HTTP/2, naming the record in `Garam-Live-Record`.
   The relay sends it on the channel at its own path and query,
   streaming the body and the answer both ways, and answers 421 naming
   the record where it holds no channel of it; `serve api` reads that
   421, and no row, as not connected and answers 503
   `bot_not_connected`.
3. **The relay is the first ADR-0337 connection.** Both ends present
   their SVIDs over TLS 1.3, verify the other's chain against the trust
   bundle, re-read at every handshake, and accept only the one whole
   SPIFFE ID `GARAM_LIVE_RELAY_PEER` names, in the trust domain
   `GARAM_SPIFFE_TRUST_DOMAIN`. The certificate and key are re-read at
   each handshake, so a renewed SVID takes effect without a restart.
   The channel and the previews are off unless these are set; half of
   them set is refused at start.
4. **The workspace routes go to the bot's place.** A port is opened
   and closed under `iam:bot.configure` on the bot, listed and
   previewed under `iam:bot.read`; the record is the one the bot's live
   declaration places it on, and the workspace is the bot's attachment
   name (CH-13). An unknown bot or workspace is 404 and a port not open
   is 404.
5. **A preview is served on its own host, before the API's
   middleware.** `GARAM_PREVIEW_HOST` names `<host>`; unset, the
   preview operation answers 409 `preview_unconfigured`.
   `openBotWorkspacePortPreview` stores a session in `preview_sessions`
   with only the hashes of its code and its token, and answers
   `https://{port}-{sandbox}.preview.<host>/.garam-preview-session?code=…`.
   That path takes the code once, within a minute, at that host alone,
   and sets the host-only cookie `garam_preview` (`Secure`,
   `HttpOnly`, `SameSite=Lax`, one hour). `serve api` answers that host
   before its session, CSRF and API middleware.
6. **Read permission is rechecked at least each minute.** Each process
   asks again whether the session's person is still a member allowed
   `iam:bot.read` on the bot at that place, and a refusal deletes the
   session and ends the request or WebSocket in flight.
7. **A guest page cannot read or set garam's credentials.** The
   preview strips `Authorization` and every cookie named `garam_*`
   before relaying, drops any `Set-Cookie` of the guest's that names
   `garam_*` or does not parse, and answers only from the Sandbox the
   address names (CH-14's `Garam-Sandbox-Uid`), otherwise 502. A
   WebSocket upgrade is relayed by the socket call (CH-13).
8. **The chart renders it from `liveChannel`.** The SVIDs come from
   Secrets the chart is given per Deployment, copied owner-only before
   start, and the bundle from a ConfigMap; a preview host without a
   trust domain is refused at render.

## Consequences

- A cluster needs cert-manager's SPIFFE issuance and trust-manager's
  bundle, and a preview needs a wildcard DNS name, certificate and route
  for `*.preview.<host>` to `serve api`; the chart README says how to
  check each.
- A channel's holder is one row per record; a connector that reconnects
  to another replica replaces it there, and a call in flight on the old
  one finishes.
- A preview's session is one row a person opened; it outlives no hour
  and no refusal.

## Signs the decision was wrong

- The relay hop adds latency a preview's WebSocket notices.
- Records outnumber what one row per record and a lookup per call can
  serve, and holders need a cache or a stream.

## Rejected

- **A shared bearer key between `serve api` and `serve machine`.**
  ADR-0337 binds programs inside our servers to SPIFFE mutual TLS and
  withdraws shared keys between them.
- **Accept the channel in `serve api`.** The connector's credential is
  checked on the machine listener, with its TLS and its instance
  identity; `serve api` is a plaintext browser API.
- **Relay calls through PostgreSQL `LISTEN`/`NOTIFY`.** A preview
  streams bodies and WebSockets both ways, which a notification does
  not carry.
- **A stateless signed preview session.** The code must be taken once,
  and a refusal must end a session at once; both need a row.
