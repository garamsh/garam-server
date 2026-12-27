# ADR 0370: A native client's session is bound to the key its code redemption proved, refreshes only by that key and lapses after ninety days unused

> Status: accepted; amends ADR-0362; amended by ADR-0458
> Date: 2026-12-21

Drafted by the worker building the sign-in side of
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 8 (S3 of the bot identity standard's plan). That decision says
a device is a session bound to a key, that a native client's code
redemption and each refresh carry a DPoP proof, that the session row
keeps the key's thumbprint and that a refresh token unused for 90 days
lapses. It leaves out what a refresh with another key does, what counts
as a use, what becomes of the sessions that exist and of the CLI's.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **A native client's session is a CLI session today.** The code flow
  opens a `sessions` row of kind `cli` named for the client, with the
  CLI's two tokens and a refresh token lasting thirty days from each
  refresh (ADR-0120, garam ADR 0340). Nothing ties it to a key.
- **The token endpoint already verifies proofs.** `dpop.Verifier`
  checks a proof's signature, method, URL, age and nonce, and spends its
  `jti` for its key (ADR-0191); the machine listener's exchange uses it.
- **The CLI's device grant is another client.** `garam-cli` signs in by
  RFC 8628 and refreshes at the device endpoint with no key, and the
  plan keeps it as it is.

## Decision

1. **A native client's code redemption and each refresh carry one DPoP
   proof.** The `DPoP` header holds a proof for `POST` of the token
   endpoint with a nonce garam issued, verified before anything else
   is read, so a proof refused leaves the code unspent. A proof missing,
   malformed, spent or naming another request answers
   `invalid_dpop_proof`; one without a current nonce answers
   `use_dpop_nonce` with the nonce in `DPoP-Nonce`. A web client's
   redemption carries none and ignores one. An issuer that registers a
   native client without a verifier does not start.
2. **The redemption binds the session.** `sessions.cnf_jkt` holds the
   RFC 7638 thumbprint of the proof's key. The request may carry
   `device_name`, at most 100 characters, kept in `sessions.device_name`
   and shown as the session's name; the client the session opened for
   stays in `name`, which the refresh reads.
3. **A refresh is by the same key and by no other.** The update that
   spends the refresh token names `cnf_jkt`, so a refresh token
   presented with another key's proof updates no row: it answers
   `invalid_grant` and is not spent, and the device holding the key
   refreshes next. A stolen refresh token without its key can neither
   refresh nor spend the owner's.
4. **A bound session's refresh token is not the CLI's.** The CLI's
   refresh, at the device grant's endpoint, updates only a row with no
   `cnf_jkt`, so a device's refresh token cannot be spent there with no
   proof.
5. **A device's refresh token lives 90 days from its last use.** Each
   redemption and refresh issues a refresh token lasting
   `DeviceRefreshTTL`, 90 days, and sets `sessions.last_used_at` to the
   write's time. That is the only use there is: an access token's
   presentation moves nothing, so the lapse is counted from the last
   time the device proved its key and a read of any route writes no
   row. A lapsed session stays for the prune every sign-in runs.
   The CLI's thirty days stand.
6. **The list names the device and its last use.** `GET
   /v1/me/sessions` answers `name` as the device's name where there is
   one, and `lastUsedAt` for a device alone; `expiresAt` of a device is
   its refresh token's lapse, as a CLI's is.
7. **A session already open stays unbound and is refreshed by no one.**
   A native client's session opened before this has no key and the
   client's id for its name. The refresh that must name a key finds no
   row; the CLI's key-less refresh refuses a session named for a
   registered native client (`GARAM_IDENTITY_CLIENTS`, kind native), so
   neither door opens it and the person signs in again. Its access token
   lives out its hour. A device's refresh also names its client in the
   update, so a refresh token is not spent by a request for another
   client.
8. **Revoking is as it was.** Deleting the session row cuts the device
   with its key; nothing else holds it.

## Rejected alternatives

- **Move `last_used_at` on every access token presented.** One write per
  request on a table every request reads. The refresh is already the
  device's periodic proof of its key, and an access token lives an hour.
- **Spend the refresh token on a refresh by another key.** A holder of
  a leaked refresh token could end the owner's session by presenting
  it, and the owner could not tell a leak from a lapse.
- **Answer `invalid_dpop_proof` for another key's refresh.** The proof
  verifies; what fails is the session's grant. RFC 9449 §5 words a
  proof's key not matching the token's as a grant error.
- **Bind a session without a nonce.** A proof made in advance would
  redeem a code later; the nonce is what the machine listener asks of a
  proof at its token endpoint too (ADR-0191 decision 5).
- **Delete the unbound native sessions in the migration.** They are not
  told from a CLI's by anything but the name, which the migration
  cannot match to the clients a deployment registers; the refresh
  refuses them by that name at the next use instead.

## Consequences

- A native client must make and keep a key, and retry once on
  `use_dpop_nonce`. The desktop's key and its storage in the keychain
  are G2 and D1 of the plan.
- A device unused for 90 days must sign in again, as a person on a
  CLI unused for thirty does now.
- A device's access token is still presented as a bearer: S5 reads the
  session's key when it asks for a bot assertion, and refuses a session
  with none.
- `sessions` gains `cnf_jkt`, `device_name` and `last_used_at`
  (migration 000173), which exist together for a device's row.

## Signs the decision was wrong

- Persons report a device signed out within 90 days of use: a use that
  is not a refresh was meant to count.
- A device holds more access tokens than its refreshes explain, which
  would mean `last_used_at` is read as presence.
