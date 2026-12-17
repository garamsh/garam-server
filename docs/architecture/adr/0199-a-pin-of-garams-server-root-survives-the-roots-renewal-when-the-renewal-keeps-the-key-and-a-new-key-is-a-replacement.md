# ADR 0199: A pin of garam's server root survives the root's renewal when the renewal keeps the key, and a new key is a replacement

> Status: accepted
> Date: 2026-11-29

Append-only: once merged, the body below is not rewritten. A fact
later found wrong is corrected in an appended note, not edited out;
a revised decision is a new ADR that supersedes this one.

## Context

A bot's connector dials garam-machine and verifies garam against a
root it holds, a file `--garam-root-file` names (garam-bot#1207).
aurora's `tls.md` asks whether that pin survives the root's own
renewal, and no garam document answers (garamsh/aurora#937 item A-5,
#2089).

[ADR-0040](./0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)
decided that every machine caller pins the one root that signs the
listener's certificate, that garam never holds its key, and that the
root outlives the certificates it signs by years. Its consequences
say that the root's own rotation is a restart and invalidates what
every holder has. That sentence does not tell a renewal of the root's
certificate, which keeps its key, from the replacement of the key.

The two differ in what a verifier checks. A leaf is verified by the
signature of the key that signed it and by the validity of the
certificate it chains to. A certificate renewed for the same key and
subject verifies every leaf the earlier one verified; a certificate
for another key verifies none of them.

garam's answers carry the root only where they carry a credential:
`serverRootPem` is in the agent-token mint answer and the standalone
enrollment answer (`platform/api/machine.yaml`). The bot-token
exchange (ADR-0189 decision 2) carries none, so a connector's copy
reaches it from its deployment.

## Decision

1. **A renewal of the root keeps its key and its subject.** A new
   certificate for a new key is a replacement, not a renewal. The
   deployment owes the first: it issues the renewed certificate from
   the key the root already has, since garam never holds that key
   (ADR-0040 decision 3).
2. **A pin survives a renewal.** A pin is the root certificate a
   caller holds, and a chain to it stays valid until that certificate
   expires. The renewed certificate is therefore issued, and reaches
   every holder, before the certificate it renews expires.
3. **A connector verifies garam against every certificate its root
   file holds and accepts a chain to any of them.** The file may hold
   the old and the renewed certificate together. A connector reads
   the file when it verifies a connection and not only at its start,
   so a file the deployment replaces is the one the next connection
   verifies against.
4. **A connector learns a renewed root from its deployment's file.**
   garam adds no answer that carries it: a connector holds no
   `serverRootPem` from the bot-token exchange, and an answer
   verified under a root cannot be the way a caller learns that
   root's replacement.
5. **A replacement is a re-pin.** A new key leaves every holder's
   pin unable to verify garam, as ADR-0040 states. A deployment
   replaces it by adding the new certificate to every connector's
   root file first, then moving the listener's issuer, then removing
   the old certificate from the files. garam's own
   `GARAM_MACHINE_SERVER_ROOT_FILE` stays one certificate, the one
   its listener's pair chains to.

## Consequences

- Renewal by the same key needs no coordination beyond the overlap
  of decision 2, and a deployment may schedule it.
- garam-bot's connector owes decision 3: several certificates in its
  root file, and the file read per verification (garam-bot#1207).
- A deployment whose issuer renews the root with a new key by default
  makes every renewal a replacement and owes decision 5 each time.
- The deployment contract states the three cases (renewal,
  replacement, and what a connector holds) so that a deployment acts
  on them without reading this ADR.

## Signs the decision was wrong

- A deployment's issuer cannot keep the root's key across a renewal,
  so every renewal is a replacement and decision 1 is a rule nobody
  can follow.
- A connector's file read per verification costs more than its calls
  are worth, which would move the read to a watch on the file.
- garam begins to hand the root in the bot-token exchange's answer,
  which would make decision 4 stale.
