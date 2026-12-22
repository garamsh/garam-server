# ADR 0378: A person changes their own password from a browser session, and every other sign-in ends

> Status: accepted
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It adds to
[ADR-0041](./0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
and supersedes nothing.

## Context

- Nothing replaced a password, so an exposed one could not be rotated
  (#143).

## Decision

1. `PUT /v1/me/password` takes the current password and the new one. The
   current one is checked as at sign-in: same refusal, same bound on live
   attempts. The new one is held to registration's rule.
2. Only a browser session calls it. A CLI's and a desktop's session are
   refused, and a bot's, a delegated and a connection token name no
   session.
3. The change ends every other sign-in of the account, with the refresh
   tokens of CLIs and desktops and any device sign-in approved and not
   yet redeemed. It also ends every preview session of the account and
   every preview code not yet used, those opened from the sign-in the
   request is made on among them, since a preview session names no
   sign-in. Otherwise the sign-in the request is made on stays whole,
   the sessions web clients opened from it among them.
4. The verifier, the ended sessions and the event are one statement. A
   sign-in that re-hashes the password it checked writes only over the
   verifier it checked, so it cannot put back a password changed in
   between.
5. The event is a row of `audit_account_events`: the account and what
   changed. It names no organization, since an account belongs to none,
   and no route reads it yet.

## Consequences

- An account that signs in by a provider has no password and is answered
  409; `GET /v1/me` says which it is.
- A person who forgot the password cannot use this route.

## Alternatives rejected

- **Writing the event as a change event.** Those belong to an
  organization and go with it; a password belongs to the account.
- **Ending the current sign-in too.** The person proved the password on
  it a moment ago.
