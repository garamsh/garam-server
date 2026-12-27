# ADR 0439: An invitation's token is kept as its hash alone

> Status: accepted
> Date: 2026-12-27

## Context

- An invitation's token is a bearer secret: holding it is the whole
  claim to the invitation (ADR-0006, ADR-0136).
- garam keeps a secret it only has to recognise as its hash, as it does
  a session's and a bot's token.
- Links already handed out have to keep opening their invitations.

## Decision

1. **The invitation's row keeps the SHA-256 of its token and not the
   token.** The token is answered or mailed once, when the invitation is
   made, and a presented one is found by its hash.
2. **The migration moves the rows already there to their hash**, so a
   link handed out before it opens the same invitation.
3. **The organization's history names an accepted invitation by its
   id** (ADR-0136), not by anything made from its token.
4. **A sign-in's state is the one place a token is still kept as
   written.** A sign-in with a provider started from an invitation link
   holds the link's path, token included, in
   `oauth_states.return_path` so the person lands back on it (migration
   000045). The callback deletes the row. A sign-in left unfinished
   keeps it for 10 minutes, after which nothing reads it, but the row is
   deleted only when the next sign-in with a provider starts or an
   account erasure clears the states. The text of migration 000045
   rests this on the invitations table holding the token as written,
   which this decision ends; this item is the reason now.

## Consequences

- garam cannot show or mail a pending invitation's link again. An
  administrator revokes it and invites anew.
- The column is renamed, so a Pod of the release before this one, still
  serving for the one or two minutes of a rollout after the migration
  has run, fails on invitations and on the organization's history
  screen. It writes no wrong value.
- Returning to the release before this one takes running the down
  migration as well. That cannot give a token back: it deletes the
  pending invitations, which have to be issued again, and keeps the
  accepted ones.

## Alternatives considered

- **Keeping the token sealed**, so the link could be shown again: rejected,
  nothing shows it again, and a key would still open every one.
- **Encrypting the return path**: rejected. It takes a key and a sealed
  form of its own to protect a row that is short-lived and names a token
  that stops working once its invitation is used.
