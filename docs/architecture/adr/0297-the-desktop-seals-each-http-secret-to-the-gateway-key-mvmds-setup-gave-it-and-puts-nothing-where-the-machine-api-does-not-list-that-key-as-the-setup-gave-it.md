# ADR 0297: The desktop seals each HTTP secret to the gateway key mvmd's setup gave it, and puts nothing where the Machine API does not list that key as the setup gave it

> Status: accepted;
> its Machine part superseded by [bot ADR 0095](../../../bot/docs/architecture/adr/0095-an-organizations-cluster-reaches-mvmd-through-one-agent-sandbox-provider-and-the-machine-resource-and-its-paths-go.md)
> Date: 2026-12-13

Drafted for #2795. 0296 is on `dev` and 0294 and 0295 are taken by
open PRs (#2898, #2899) when this is written, so this takes 0297.

## Context

- **What ADR-0263 decided.** On a PC set up for mvmd, the hub keeps
  each HTTP secret as a caller-owned secret of the Machine API, its
  sites as the hosts, and puts the value as spec release 6 takes it:
  in plaintext over mutual TLS to the PC (decision 3). It left sealing
  to #2795, since mvmd#1033 was a draft then.
- **What mvmd now asks.** Spec release 7 (mvmd ADR 0104) refuses a
  plaintext `value` with 422 and takes a value only sealed, with HPKE
  (X25519, HKDF-SHA256, ChaCha20-Poly1305), to one of the gateway keys
  `GET .../gateway-keys` lists, named by `keyId`, the SHA-256 of its
  public key. The seal binds the caller, the secret's name, its hosts
  and its substitution fields, so a sealed value moved to another
  secret or another host does not open. The party that lists a key is
  not to choose it: a caller seals to the key it was configured with
  (ADR 0104 item 2). So from release 7 the hub's every HTTP secret was
  refused and kept in the keyring alone.
- **What the single host lacked.** `mvmctl setup single-host` placed
  no gateway key, so `mvm-egress` held none and the Machine API listed
  none. mvmd ADR 0113 (mvmd#1059, #1060) has the setup make one X25519
  key in `/etc/mvmd/egress-keys/`, a directory of root's that
  `mvm-egress` reads, keep it on every run after, and write its public
  half beside the caller's files as `gateway-key.pem`, naming that file
  as `gatewayKey` in its answer. mvmd#1061 (#1062) made
  `lib/machineapi` require `lib/sealed` at a real version, so garam
  builds against it.

## Decision

1. **The setup's answer names the gateway key, and the hub keeps its
   path.** `mvmd_host` gains `gateway_key` (migration 0047), the path
   of the public half; `Host.GatewayKey` carries it. A setup that gave
   none, an older `mvmctl`, keeps it empty.
2. **From spec release 7 a value is sealed, and only to that key.** At
   each put the hub reads `gateway-key.pem`, parses it as an X25519
   PKIX public key, and asks the Machine API's gateway keys. It seals
   with `machineapi.SealSecret` (the caller its certificate's common
   name, the name the secret is put under, which is each bot's copy's
   name since ADR-0296, the sites as the hosts, headers only) only where the list holds a key of that ID with the
   same 32 bytes and the algorithm the seal uses. Otherwise nothing is
   sent, and the step is answered `mvmd.gateway_key` (failed
   precondition), which the hub reports as a gateway that did not take
   it (`gatewayRefused`), the secret kept in the keyring. No plaintext
   value is put to a Machine API of release 7 or later.
3. **A rotated key is followed by running the setup again.** The file
   is read at every put, never cached, and the app puts every HTTP
   secret again at each start and after `MvmdService.Enable`
   (ADR-0263 decision 2, ADR-0296), so once the setup has written a new public
   half every secret is sealed to it. A key the Machine API lists that
   the setup did not write is never sealed to.
4. **A Machine API of release 4 to 6 is put to as before**, in
   plaintext over mutual TLS, as ADR-0263 decision 3 put it; one older
   than 4 is still too old.

Rejected:

- **Sealing to whatever key `GET .../gateway-keys` lists.** The listing
  party would choose the key the hub's secrets open with, which mvmd
  ADR 0104 item 2 rules out; the hub would also seal to a key of a
  Machine API it should not trust as its own.
- **Keeping the key's bytes, or its ID, in `hub.db`.** A rotation would
  then need the hub to learn of it; the file the root setup writes is
  the one source, read at each put.
- **Sending the value in plaintext where no key is listed.** Release 7
  refuses it, and doing so where it was taken would be the plaintext
  path this replaces.

## What it supersedes

| Decision | Now |
|---|---|
| [ADR-0263](./0263-the-desktop-sets-mvmd-up-once-with-one-admin-prompt-and-keeps-each-http-secret-in-its-egress-gateway-as-a-caller-owned-secret.md), decision 3, "A value is put as release 6 takes it" | **Amended**: to a Machine API of release 7 or later a value is sealed to the gateway key the setup gave the hub; plaintext only before release 7 |

## Consequences

- On a PC set up by an `mvmctl` of mvmd ADR 0113 or later, HTTP
  secrets reach the gateway again, sealed; mvmd's records hold no
  value the gateway's key does not open.
- A PC set up before mvmd ADR 0113 answers every HTTP secret
  `gatewayRefused` until the owner turns mvmd on again, which runs the
  setup, makes the key and names it.
- A secret whose value is above 8 KiB is refused by the Machine API on
  the sealed value's size; a line break in a value is no longer seen by
  the Machine API, and the gateway checks what it opens (mvmd ADR 0104
  item 6).

## Signs the decision was wrong

- Owners on PCs set up before mvmd ADR 0113 do not turn mvmd on again,
  and their secrets stay in the keyring alone.
- A rotation done otherwise than by the setup, which the hub does not
  follow, leaves secrets sealed to a key `mvm-egress` no longer holds.
