# ADR 0353: Anyone registers a password account, and joining an organization stays by invitation

> Status: accepted
> Date: 2026-12-21

This ADR implements decision B1 of garam#3189. It supersedes the part
of [ADR-0041](./0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
titled "A password account is created only by an invitation", and the
part of the same ADR that says registration takes no attempt slot. The
rest of ADR-0041 stands, and so does
[ADR-0006](./0006-invitation-tokens.md).

## Contents
- Context
- Decision
- Consequences
- Rejected alternatives

## Context

- **Registration was invitation-only.** ADR-0041 made the invitation
  token the authorization to create a password account. Its reasons
  were these: garam verifies no email address, has no anti-abuse
  machinery, and an account in no organization "has nothing to do
  here".
- **No first user could get in.** The UI/UX review of 2026-12-20
  (garam#3189) found that production had no way to admit a first or
  test user. Invitations are made only by a signed-in administrator,
  the production image carries no command that makes one, and
  `garam bootstrap-owner` makes only the first account of an empty
  database ([ADR-0239](./0239-the-first-account-of-an-empty-database-is-made-by-garam-bootstrap-owner.md)).
  The login page also said that a first sign-in creates an account,
  which contradicted invitation-only registration and had no link to
  register.
- **An account in no organization now has something to do.** A person
  signed in with no membership can create an organization, and that is
  how the desktop app's first bot gets a place to work.
- **The owner decided.** The review offered three ways to register:
  keep invitation-only and add an operator command, make Google
  sign-up the only way, or let anyone register. Decision B1 chose the
  third ([decision comment](https://github.com/garamsh/garam/issues/3189#issuecomment-7888921264)).

## Decision

**Decision (sauce, 2026-12-20): anyone may register a password account,
and joining an organization stays by invitation.**

1. **The invitation token is optional on registration.**
   `registerPassword` (garam `api/openapi.yaml`, garam#3196) takes a
   username and a password. Joining stays by invitation:
   - With a token, the request does what ADR-0041 set out. It claims
     the invitation, creates the user, the credential and the
     membership, and spends the invitation.
   - Without a token, it creates the user and the credential and
     nothing else. The account belongs to no organization until it
     creates one or accepts an invitation.
2. **The answer always carries the user.** It is
   `PasswordRegistrationResult`: `user`, plus `membership` when an
   invitation was presented, so an invited registration still says
   where it joined.
3. **A registration without an invitation takes a slot in a bound of
   the sign-ups' own, and keeps it.** It records a row in
   `sign_up_attempts`, with the client's address, before any verifier
   is derived or any row is written, and the row holds for the
   sign-up window (ten minutes) whatever the registration answers.
   - The statement that writes refuses past two counts:
     `MaxLiveSignUps` (1024) live in the deployment, and
     `MaxSignUpsPerClient` (5) live for the one address. Past either,
     the request answers `429 resource_exhausted` and creates nothing.
     This is [ADR-0030](./0030-the-login-write-rate-is-bounded-at-the-store.md)'s
     shape applied to a new unconditional write.
   - The table is not `password_attempts`. A caller who fills the
     sign-up bound sheds sign-ups and never a password sign-in, and
     the failed sign-ins ADR-0041 bounds cannot shed a sign-up.
   - A registration that presents an invitation takes no slot, as
     before: the token gates it.
4. **The client's address is the connection's peer, unless the peer is
   a proxy the deployment trusts.** `GARAM_API_TRUSTED_PROXIES`
   (`api.trustedProxies` in the chart) lists them, in the form
   `GARAM_MACHINE_TRUSTED_PROXIES` takes
   ([ADR-0200](./0200-the-machine-listener-reads-a-clients-address-from-a-proxy-protocol-header-only-from-configured-proxies-and-labels-an-exchange-by-the-subject-it-issued-to.md)).
   - From a listed peer, `X-Forwarded-For` is read from its right end:
     each listed hop is skipped, and the first address no listed proxy
     holds is the client. Everything left of it is what the client
     sent, so it is never read, and a client cannot pick its own key.
   - The site registers from its server, so it carries on the chain
     the proxy in front of it wrote. A deployment lists the range the
     site and the console reach the api from.
   - With nothing listed, the peer is the client. Behind the site that
     is the site's own address, so every sign-up through it shares one
     address's five.
5. **The site offers registration to anyone.** The login page links
   to `/register` whichever providers the deployment registers. The
   register form asks for no token: an invitation link supplies it
   hidden, and without one the account joins nothing and lands on the
   console's front page.
6. **A provider's first sign-in is unchanged.** It already creates an
   account in no organization, which is the same thing this ADR now
   allows a password to do.

## Consequences

- A person reaches garam.sh, registers, and creates an organization
  without anyone's invitation, so a deployment's first users get in.
- **Anyone can register.** garam still verifies no email address. A
  username is first-come, and an account nobody uses keeps its username.
- **One address makes five accounts per ten minutes.** A caller with
  many addresses can still fill the deployment's 1024 and shed every
  sign-up for up to ten minutes, which is ADR-0030's trade, taken
  knowingly. Password sign-ins, and Google and Apple sign-in, are
  bounded separately and are unaffected.
- **The per-address bound needs the deployment's proxies listed.**
  Unlisted, the site's address is every visitor's, and the site's
  sign-ups share five per ten minutes. Listed but with a proxy in
  front of the site that does not append the client's address, the
  chain's rightmost entry is whatever the client wrote.
- **No CAPTCHA and no email check.** A deployment that needs more puts
  it in front of the api.
- **Organizations are unchanged.** An organization still grows only by
  invitation (ADR-0006). Registering admits nobody to an organization.
- **Mid-registration failures.** A registration without an invitation
  that fails after the user row is written deletes the user, which
  takes the credential with it. If the process dies between the two
  writes, a user with no credential remains and its username stays
  taken — the residual ADR-0041 already named.

## Rejected alternatives

- **Keep invitation-only and add an operator command that makes an
  invitation.** This admits only people an operator already knows. A
  person who finds garam.sh still cannot get in, which is the flow the
  review found broken.
- **Make Google sign-up the only way in and hide the password form.**
  This requires a Google account and leaves a deployment with no
  provider configured with no way in at all.
- **Sharing the password-attempt bound.** It was this ADR's first
  draft. One table would let a caller who floods sign-ups shed every
  real person's password sign-in for ten minutes, a lever larger than
  the one it bounds.
- **A per-address bound kept in the process.** `operator.NewLimiter`
  counts per process, so every replica would be another five. The row
  in the table is counted by the statement, across replicas.
- **Trusting `X-Forwarded-For` from any peer, or reading its left
  end.** Either lets the client write the address it is counted
  against.
- **Email verification before the account exists.** garam sends no
  mail to unverified addresses and has no mail-delivery dependency on
  this path. Building one is a decision of its own and is not needed
  to let a person in.
