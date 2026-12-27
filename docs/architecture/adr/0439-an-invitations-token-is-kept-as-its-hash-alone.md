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

## Consequences

- garam cannot show or mail a pending invitation's link again. An
  administrator revokes it and invites anew.
- Rolling the migration back cannot give a token back. It deletes the
  pending invitations, which have to be issued again, and keeps the
  accepted ones.
- A release from before this decision, still serving while the
  migration has run, reads and writes no invitation.

## Alternatives considered

- **Keeping the token sealed**, so the link could be shown again: rejected,
  nothing shows it again, and a key would still open every one.
