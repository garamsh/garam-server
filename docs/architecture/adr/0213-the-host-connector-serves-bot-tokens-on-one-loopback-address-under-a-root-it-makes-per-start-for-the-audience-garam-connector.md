# ADR 0213: the host connector serves bot tokens on one loopback address, under a root it makes per start, for the audience garam-connector

> Status: accepted
> Date: 2026-12-06

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Task G4 of the local-bot goal, garam#2207. garam-bot's interface 6
(`bot-token/v1alpha1`) and interface 12 (`daemon/v1alpha1`) are read in
its `api` module at `v0.17.0`, and its daemon at commit
`a94ae92bd324421254cc5000705d02dc2f64cced`.

## Context

A PC has no cluster to give the connector a certificate, an issuer or a
Service name. Interface 6 leaves open what the daemon issues as the
place's credential to a host's process: it "is decided with the daemon".
At the commit read, the daemon's host child is issued no credential of a
bot token server and reads no binding's `botTokenUrl`. garam-bot#1367
gives the runtime a controller binding and does not name the daemon's
side.

## Decision

1. **One listener on a loopback address**, `127.0.0.1:8445` unless
   configured. A configured address that is not loopback, or names no
   port, is refused. The daemon's `garam` binding names it.
2. **The connector is its own certificate authority.** Each start makes
   a root held in memory and a leaf under it, replaced while running.
   The binding's `trust` is that root, so a restart writes the binding
   again and a replaced leaf changes nothing a client holds. The write
   keeps the binding's other members and holds the revision read. A
   binding of the daemon's configuration is left as it is and logged.
3. **A place credential names the audience `garam-connector`**, the
   cluster connector's default. Beyond that it is verified as interface
   12 CRED-4 says, against the daemon's keys, and as interface 6 CRED-2
   and CRED-3 say.
4. **A credential is a host's.** The daemon's `sub` names its host
   child, so every request names its bot in `Garam-Bot`, and a bot is
   one the place's namespace holds, owned by `garam`, not stopped, that
   the connector applied under its current registration.
5. **A Bot is the one applied while its generation and write annotation
   are those of the connector's own write.** The connector puts a random
   value in the annotation `connector.garam.sh/write` at each write, and
   writes every declared Bot once after a start. Interface 12's
   `revision` moves with a Bot's status, and its entry carries no uid.
6. **A credential is spent by its issuer, `jti` and bot.** One with no
   `jti` is refused: the same credential has more than one spelling.

## Consequences

- No certificate or key of this server is written to disk.
- A Bot made again by a writer that copies the annotation, at the same
  generation, passes for the one applied.
- A restart of the connector writes each declared Bot again, and until
  then none obtains a token.
- A request not yet verified costs two reads of the daemon, whose keys
  its signature is checked against.
- Until the daemon writes the binding again after a restart of the
  connector, a client holds a root that no longer verifies the server.
- No bot obtains a token this way until garam-bot's daemon gives its
  host child a credential and the binding, and the child asks.
- The server's handling of a single bot's own credential (CRED-1) is
  exercised by the conformance suite alone: no daemon issues one.

## Signs the decision was wrong

- The daemon gives its host child a credential of another audience, or
  a bot's process one of its own.
- A second program on the computer has to trust this server and cannot
  read the daemon's binding.
