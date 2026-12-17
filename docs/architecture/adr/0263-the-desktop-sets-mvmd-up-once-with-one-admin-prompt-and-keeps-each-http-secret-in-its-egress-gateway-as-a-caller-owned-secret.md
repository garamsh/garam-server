# ADR 0263: The desktop sets mvmd up once with one admin prompt and keeps each HTTP secret in its egress gateway as a caller-owned secret

> Status: accepted; amended in part by ADR-0296 (decision 2: the gateway keeps a copy of a secret for each bot given it) and ADR-0297 (decision 3: a value is sealed to the gateway key from spec release 7)
> Date: 2026-12-12

Drafted for #2485. 0254 to 0262 are on `dev` when this is written,
so this takes 0263.

## Context

- **What the owner decided.** Where mvmd is on the PC, every workspace
  goes out only through mvmd's egress gateway, and garam hands the
  gateway the secrets it may put in; garam turns mvmd on for the user,
  who need not know mvmd (#2467, decisions of 2026-12-11). The default
  is on, and a PC whose owner refuses, or without KVM, runs without
  mvmd, as #2478 built it (#2485). A model key goes through the LLM
  gateway and not as a swapped value, and a Claude subscription token
  is never put in a gateway (#2715, decisions of 2026-12-12 11:04 and
  11:12).
- **What mvmd offers.** `mvmctl setup single-host --user <login>`, run
  once as root, sets the PC up and issues one caller certificate; it
  answers one line of JSON and an exit code: 0 `ready`, 3 `no-kvm`, 4
  `host-unfit`, 1 `failed`, each but `ready` having changed nothing
  needed (mvmd ADR 0089, `docs/operations/naru/set-up-a-single-host.md`).
  The caller's key, certificate and the authority to trust are files of
  the user's under `/var/lib/mvmctl/callers/garam/`; the certificate
  lasts 90 days and renews in its last 30 at `POST .../renew`. The
  Machine API at `https://127.0.0.1:7600` keeps a caller's secrets
  (`PUT`/`GET`/`DELETE .../secrets/{name}`, spec release 4; `body`,
  `query` and `provider` from release 6), and a Machine binds them by
  `gatewayHosts` and `secretBindings`; single-host mode serves both
  (mvmd ADR 0081, 0083, `machines.md` MA-51 to MA-53).
- **What changed in mvmd while this was written.** mvmd#1033 merged
  on 2026-12-12: spec release 7 seals a value to a gateway key, refuses
  a plaintext one, and lists the keys at `GET .../gateway-keys` (mvmd
  ADR 0104). `mvmctl setup single-host` places no gateway key; until
  one is placed in `/var/lib/mvm-egress/keys`, the host takes no secret
  (mvmd `docs/operations/egress-gateway.md`, The gateway key).
- **What garam has.** A secret is a name, a kind, its sites and a value
  in the keyring (ADR-0227, ADR-0247). The desktop already runs
  privileged steps through pkexec (garam-bot ADR 0057).

## Decision

1. **The app runs mvmd's setup once, at its first start with mvmd
   installed.** It runs `pkexec /usr/bin/mvmctl setup single-host
   --user <the user garam runs as>` after the window is up and keeps
   what it came to in `hub.db` (`mvmd_host`): `ready` with the Machine
   API's URL, the paths of the three caller files and the certificate's
   end; `noKvm` or `hostUnfit` with the conditions mvmd names;
   `failed` with its error; `refused` for pkexec's 126 and 127;
   `noPkexec` where pkexec is not there. A PC without `/usr/bin/mvmctl`
   is `notInstalled` and keeps nothing, so a later install is asked at
   the next start. Every state but `unasked` is asked no more at a
   start; the owner turning protection on (`MvmdService.Enable`) runs
   setup again, which mvmd makes safe to repeat. No key is kept in
   `hub.db`, only paths.
2. **On a PC set up, each HTTP secret is also a caller-owned secret of
   the Machine API**, named by the hub's identifier of the secret, with
   the secret's sites as its `hosts`. Adding or changing a secret puts
   it, removing it deletes it, each after the keyring and `hub.db`
   have taken the step. A gateway that does not take a step leaves the
   hub's step taken and is answered as `gatewayRefused`, and the app
   brings the gateway in step at every start: every HTTP secret put
   with the value the keyring holds now, and every other secret of the
   caller deleted. A model key and a secret of another kind are not put
   (#2796 carries the model key's route).
3. **A value is put as release 6 takes it**: in plaintext over mutual
   TLS 1.3 to the PC itself, trusting the setup's authority alone, and
   substituted in a request's headers only, mvmd's default. A site that
   is an address, which the gateway takes no secret for, is refused
   before anything is sent. A Machine API older than release 4 is
   answered as too old.
4. **A caller certificate in its last 30 days renews at the app's
   start** for a new key, written beside the old files and renamed over
   them, the key first.

Rejected:

- **Setting mvmd up only when a bot is first put on mvmd.** The owner
  set the default to on; asking at the first start is the one prompt
  the decision allows, and a bot is then put on mvmd with nothing more
  to ask.
- **Asking again at every start after a refusal.** A refusal would
  become a prompt the owner cannot stop; Enable asks again on their
  word.
- **Running the setup from the frontend's first-run flow.** It would
  make the core's protection wait on a screen; the core runs it, and
  the screen reads `MvmdService.Host`.
- **Turning on mvmd's body and query substitution for every secret.**
  It would put the value in any body that holds the placeholder, which
  a site can echo; headers alone are mvmd's default, and the hub's own
  `send_with_secret` still serves a body or a query.
- **Sealing the value now.** mvmd#1033 was a draft when this was
  decided; the hub follows it in #2795, which needs a gateway key on
  the PC as well.

## What it supersedes

| Decision | Now |
|---|---|
| [ADR-0227](./0227-a-desktop-secret-is-a-keyring-value-with-its-sites-and-a-bot-sends-with-it-through-the-hub-or-is-given-it-as-an-unprotected-environment-variable.md), decision 1, "the value in the Secret Service keyring alone" | **Narrowed** on a PC set up for mvmd: an HTTP secret's value is also in mvmd's single-host records, as a caller-owned secret only mvmd's gateway puts in a request |

## Consequences

- A PC with mvmd asks for admin rights once, after the window is up;
  one without mvmd, or whose owner refuses, runs as before, its secrets
  in the keyring alone.
- mvmd's records hold the HTTP secrets' values until the hub seals
  them (#2795). A Machine API of release 7 or later refuses the
  plaintext value, so on such a PC every HTTP secret is answered
  `gatewayRefused`, kept in the keyring alone, until #2795 lands and a
  gateway key is on the PC.
- On a PC without mvmd, or whose setup did not end `ready`, the hub
  asks nothing of the gateway: no site is checked against it and no
  value is read for it.
- A secret whose value mvmd refuses (above 8 KiB, or a line break) or
  whose site is an address is kept in the keyring and named as not
  taken by the gateway.
- A Machine does not yet bind the secrets: the daemon making a bot's
  workspace a Machine of this host with the secrets its owner gave it is
  #2485's next part.

## Signs the decision was wrong

- Owners dismiss the first-start prompt often enough that most PCs that
  could run mvmd do not.
- The gateway refuses many owners' secrets for their sites or values.
- A renewal that stops between the two renames leaves a key and a
  certificate that are not one pair.
