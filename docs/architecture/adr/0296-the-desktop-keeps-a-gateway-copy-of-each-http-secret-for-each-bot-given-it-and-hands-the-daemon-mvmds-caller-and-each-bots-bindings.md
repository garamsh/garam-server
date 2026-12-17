# ADR 0296: The desktop keeps a gateway copy of each HTTP secret for each bot given it, and hands the daemon mvmd's caller and each bot's bindings

> Status: accepted;
> its Machine part superseded by [bot ADR 0095](../../../bot/docs/architecture/adr/0095-an-organizations-cluster-reaches-mvmd-through-one-agent-sandbox-provider-and-the-machine-resource-and-its-paths-go.md)
> Date: 2026-12-13

Drafted for #2485, the daemon's part. 0294 and 0295 are taken by open
PRs (#2898, #2899) when this is written, so this takes 0296. It amends
[ADR-0263](./0263-the-desktop-sets-mvmd-up-once-with-one-admin-prompt-and-keeps-each-http-secret-in-its-egress-gateway-as-a-caller-owned-secret.md),
decision 2, and is the hub's side of garam-bot ADR 0086.

## Context

- **What the owner decided** (#2485, 2026-12-13, option (a)): the hub
  hands the daemon garam's mvmd caller certificate and key over
  interface 12 at its start and at every renewal; the daemon keeps them
  in memory alone; only the hub renews and registers.
- **What mvmd allows.** A Machine's secret bindings are fixed when it
  is made (mvmd#884), and a binding names a secret of the caller (MA-53).
  A secret is taken back from a running Machine by deleting it from the
  gateway, which then refuses the requests that need it.
- **What ADR-0263 built.** One caller-owned secret for each HTTP
  secret, named by its identifier. Deleting it to take the secret back
  from one bot would take it from every bot given it.
- **What the daemon now takes** (interface 12 release 0.18.0,
  LINK-1 to LINK-5): `PUT /daemon/v1alpha1/providers/mvmd/link` with
  the Machine API, the loopback mvm-proxy, their authorities, the caller
  certificate and key, and each bot's bindings.

## Decision

1. **The gateway keeps one copy of an HTTP secret for each bot given
   it and allowed it now**, named `g` and 40 hex digits of a hash of the
   secret's identifier and the bot, with the secret's sites as its
   hosts. Allowed is the permission check, which also reads the bot's
   organization's decision. Adding, changing or removing a secret, and
   giving or taking it back, brings the gateway in step: every copy put
   with the keyring's value, every other name of the caller deleted,
   ADR-0263's one-per-identifier names among them. Taking a secret back
   from a bot deletes that bot's copy at once.
2. **A bot on mvmd sends a stand-in, not the value.** Its variable for
   an HTTP secret holds `garam-secret-` and 40 hex digits of a hash of
   the secret and the bot, which the gateway swaps for the value in a
   request to one of the secret's sites. A bot not on mvmd, or any bot
   while the gateway is not ready, is given the value as before.
3. **The hub hands the daemon the link** at the app's start and every
   minute where it differs from the one last handed or the daemon says
   its mvmd provider is not ready: the Machine API's URL and authority,
   mvm-proxy's address and authority (read from `mvmctl setup
   single-host`, kept in `mvmd_host`, migration 0046), the caller's
   certificate and key read from their files, and each bot's bindings,
   a site without a port given port 443. It renews the certificate
   first where it is due. A daemon that does not link an mvmd provider
   is handed nothing.

Rejected:

- **One copy per secret, taken back by re-making the bot's Machine.**
  A running Machine would keep the secret until it ended.
- **The daemon reading the caller's files.** The owner chose the hub
  to hand them, so the key lives on disk where mvmd's setup put it and
  in the daemon's memory alone.
- **Handing the link only on a change the hub makes.** A daemon that
  restarts holds nothing; asking it each minute hands it again.

## Consequences

- A PC set up before mvm-proxy's address was in the setup's answer is
  handed no link until mvmd's protection is turned on again, which
  reruns the setup.
- A secret given to a bot reaches its workspace when the workspace is
  next made; taking one back is felt by a running one at once.
- The gateway holds as many copies as there are grants.

## Signs the decision was wrong

- Owners give one secret to many bots often enough that the gateway's
  copies grow past what it keeps well.
- Bots on mvmd fail because a tool checks the shape of a key before
  sending it, which a stand-in does not have.
