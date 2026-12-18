# Adapter

How garam-server builds the one adapter that carries messages between
garam's message API and a bot runtime: which code enforces the
contract, what it runs on, and the tests that hold it.

The contract the adapter meets is garam's, not this document's.
garam's `docs/architecture/adapter.md`, read at garamsh/garam commit
0f5157f7033acbf697ccfe5944bef8b3eff7aa6e, is authoritative for what an
adapter must do and what it rests on in the runtime: token mode, the
delivery loop, completion, the lease, watching, readiness and the
outbox. The routes it calls are `api/machine.yaml`, tag `message`, in
the garam version `platform/go.mod` pins. This document says where
garam-server keeps each of those rules and does not restate them.

The adapter is `garam adapter`, a subcommand of the one CLI and not
one of `serve`, since it serves nothing:

- `platform/internal/cli/delivery.go` reads its settings, refuses
  what it cannot run on and builds the loop.
- `platform/internal/delivery/` is the loop itself: the claim, the
  post into the gateway, the turn stream, the activation and the
  outbox forwarder.

It runs beside one bot, on whatever runs that bot
([ADR-0013](./adr/0013-agent-messaging.md)).

## What refuses a start

`platform/internal/cli/delivery.go` refuses to build the loop, and the
process exits, when any of these is missing:

- **The bot and garam.** `GARAM_ADAPTER_AGENT`, which holds the bot's
  GRN, and `GARAM_ADAPTER_MACHINE_URL`.
- **The three control settings, together.**
  `GARAM_ADAPTER_CONTROL_URL`, `GARAM_ADAPTER_CONTROL_ROOT_FILE` and
  `GARAM_ADAPTER_PLACEMENT_TOKEN_FILE`. Every bot's write is fenced
  by an activation, so an adapter with no lifecycle authority to ask
  could carry nothing
  ([ADR-0084](./adr/0084-the-adapter-activates-its-generation-and-reports-runtime-status-under-a-contract-garam-owns.md),
  [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)).
- **The outbox.** `GARAM_ADAPTER_OUTBOX_DIR`, beside the control
  settings, so every adapter forwards one.
- **Both token files.** `GARAM_ADAPTER_TOKEN_FILE` and
  `GARAM_ADAPTER_CONTROL_TOKEN_FILE`; one without the other refuses
  as neither does
  ([ADR-0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)).
- **The two roots.** `GARAM_ADAPTER_SERVER_ROOT_FILE` and
  `GARAM_ADAPTER_CONTROL_ROOT_FILE` must each name a file holding a
  certificate.
- **Addresses of the wrong shape.** A machine URL that is not a URL,
  and a control URL that is not https.

`GARAM_ADAPTER_GATEWAY_URL` defaults to the loopback address the
runtime binds, and `GARAM_ADAPTER_SIGN_MESSAGES` is off unless set
([ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)).

## The defaults it runs on

**The lease, its ceiling, the attempt count, a claim's wait and the
poll interval are the message service's Go defaults, and nothing a
deployment sets moves them.** `garam serve machine` builds the message
service on the zero-value `message.Config`
(`platform/internal/cli/machine.go`), and no flag, environment
variable or chart value names any of the five. Each takes its
constant in `platform/internal/message/service.go`: `DefaultLease`,
`DefaultLeaseCeiling`, `DefaultAttempts`, `DefaultWait` and
`DefaultPollInterval`.

Widening one is an edit to those constants. They are narrow on
purpose ([ADR-0018](./adr/0018-delivery-acknowledgement.md)), and
garam's `adapter.md` §The lease states when the reason for that
expires; read it before the edit.

The adapter's own intervals and bounds, the retry delay, the claim
and call timeouts and the status and outbox intervals, are
`delivery.Config`'s defaults in `platform/internal/delivery/service.go`.
`platform/internal/cli/delivery.go` sets only `ForwardSignature`, so
nothing a deployment sets moves those either.

## Subscriptions

**Built in part: one subscription exists, and watching is unbuilt.**
`readTurns` (`platform/internal/delivery/service.go`) opens the one
subscription the loop holds, on the gateway's turn events, and it
carries turn endings: consuming and completing together. It opens
again after a drop, and the loop asks the runtime about every message
it holds once it has.

**Watching is unbuilt on this side.** garam's half is there: a claim
and a renewal answer with the watcher count, and the machine listener
serves the route a forward arrives on. Nothing in
`platform/internal/delivery/` reads that count, posts a turn event or
opens a subscription to forward one
([ADR-0022](./adr/0022-watching-an-agent.md)).

## Readiness

**Nothing implements this.** Readiness is decided as a monitoring
subscription the adapter opens fresh, of its own
([ADR-0013](./adr/0013-agent-messaging.md)), and nothing in
`platform/internal/delivery/` or `platform/internal/cli/delivery.go`
opens one. The adapter listens on no port, so it answers no probe
either (§Open questions).

## The outbox

- **The forwarder offers only the bot's own entries.** `outboundOf`
  (`platform/internal/delivery/forward.go`) sets aside an entry whose
  bot is not the GRN the adapter runs under, before any call to
  garam, and leaves its file where it is. A runtime restarted under a
  new GRN leaves such entries behind, and they stay. It sets aside an
  entry naming another channel, one with no creation time and one
  whose content is empty or larger than garam admits the same way.
- **The runtime writes the entries, and nothing here does.** An entry
  is `<id>.json`, written whole under a dot-prefixed temporary name and
  then renamed, which garam's `adapter.md` §Foreign facts this rests on
  anchors in Sherlock's `tools/message_send/message_send.go`.
  `platform/internal/delivery/outbox.go` reads only that shape and
  skips a temporary name. No code under `platform/` writes an entry
  outside the tests, whose writers in
  `platform/internal/delivery/forward_test.go` and
  `platform/tests/integration/adapter_outbox_test.go` write one the
  same way.

## The tests that hold it

| Test file | Holds |
|---|---|
| `platform/internal/delivery/token_mode_test.go` | Reading each token file before every call, a refused token retried with the outbox kept, a file that is not whole waited out, the two tokens kept apart, and a rewritten token asking a paused activation again, against stand-ins |
| `platform/tests/integration/adapter_token_test.go` | The two audiences kept apart and a recovery resumed by the next generation, against the real listener |
| `platform/tests/integration/adapter_test.go` | The delivery loop, a replacement fencing the generation before it, a replay of the activation across refresh and restart, and content garam signed reaching the runtime so it verifies |
| `platform/tests/integration/adapter_outbox_test.go` | A reply forwarded under `durable-delivery.v2` and removed on its acknowledgement |
| `platform/internal/delivery/forward_test.go` | The forwarder's set-asides, entries under an earlier GRN among them, and its retries |
| `platform/internal/cli/delivery_test.go` | The settings: each refusal §What refuses a start lists |

## Open questions

- **Where the adapter's code lives.** It runs beside a bot, on
  whatever runs the bot, while its code is here. Whether it moves to
  garam under the repository split (garamsh/garam#3013) is not
  decided.
- **What the adapter owes a scheduler.** It runs as a native sidecar
  that outlives the bot
  ([deployment-contract.md](./deployment-contract.md) §Termination),
  and answers no probe; whether anything outside it reads its
  readiness is not decided.
