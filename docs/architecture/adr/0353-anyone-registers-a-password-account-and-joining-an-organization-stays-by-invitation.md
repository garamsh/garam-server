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
3. **A registration without an invitation takes a slot in the
   password-attempt bound, and keeps it.** It records an attempt in
   `password_attempts` before any verifier is derived or any row is
   written, and it does not release the attempt on success.
   - The users and Argon2id hashes an unauthenticated caller can make
     are therefore bounded together with failed sign-ins:
     `MaxLivePasswordAttempts` (1024) per attempt lifetime (ten
     minutes), for the whole deployment.
   - The bound is decided in the statement that writes. Past it, the
     request answers `429 resource_exhausted` and creates nothing.
   - This is [ADR-0030](./0030-the-login-write-rate-is-bounded-at-the-store.md)'s
     shape applied to a new unconditional write.
   - A registration that presents an invitation takes no slot, as
     before: the token gates it.
4. **The site offers registration to anyone.** The login page links
   to `/register` whichever providers the deployment registers. The
   register form asks for no token: an invitation link supplies it
   hidden, and without one the account joins nothing and lands on the
   console's front page.
5. **A provider's first sign-in is unchanged.** It already creates an
   account in no organization, which is the same thing this ADR now
   allows a password to do.

## Consequences

- A person reaches garam.sh, registers, and creates an organization
  without anyone's invitation, so a deployment's first users get in.
- **Anyone can register.** garam still verifies no email address. A
  username is first-come, and an account nobody uses keeps its username.
- **Shared bound.** One bound covers both sign-ups and failed
  sign-ins. A caller who fills it with registrations sheds every
  password sign-in and registration for up to ten minutes. This is
  ADR-0030's trade, taken knowingly: keying the bound by client
  address or username would let the caller choose the key. Google and
  Apple sign-in are bounded separately and are unaffected.
- **The bound is the only defence against bulk sign-ups.** There is no
  CAPTCHA, no per-address limit and no email check. A deployment that
  needs more puts it in front of the api.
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
- **A separate bound for registrations.** Its parameters would be a
  second guess at the same cost, and it would leave the same
  deployment-wide trade. Sharing the bound that already prices an
  Argon2id hash keeps one place where that cost is limited.
- **Email verification before the account exists.** garam sends no
  mail to unverified addresses and has no mail-delivery dependency on
  this path. Building one is a decision of its own and is not needed
  to let a person in.
