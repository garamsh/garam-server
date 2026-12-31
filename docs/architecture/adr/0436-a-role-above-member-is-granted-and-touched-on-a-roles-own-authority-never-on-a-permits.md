# ADR 0436: A role above member is granted and touched on a role's own authority, never on a permit's

> Status: accepted; supersedes in part ADR-0241 (decision 2, what
> changing a member's role or removing a member asks); added to by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (decision 1 holds for every way a role is given), not built
> Date: 2026-12-27

## Context

- An organization's policy can permit one action to one principal, so a
  permit of `iam:org.invite` hands somebody the work of bringing members
  in.
- ADR-0241 decision 2 chose the actions that change members by what
  roles hold. Who is an administrator is a different matter from who may
  bring a member in, and one action cannot say both once a permit can
  give it alone.

## Decision

1. **A role above member asks `iam:org.update` as well, with the
   organization's permits left out** (ADR-0175), of the caller and of a
   bot's owner. So it is asked by inviting to such a role, by giving one
   through `updateOrgMember`, oneself included, and by changing,
   suspending, resuming or removing whoever holds one, and of adding a
   member to a team that holds an `admin` grant. A delegated token must
   carry the action too.
2. **A member stays as it was.** Inviting to the member role asks
   `iam:org.invite` alone, and so does suspending or removing a member.
3. **What asks `iam:org.delete` stands.** Granting ownership, touching
   an owner and transferring are the owner's (ADR-0241 decision 2).
4. **An invitation is asked about when it is made.** Accepting one asks
   nothing of whoever made it; a pending one is withdrawn by
   `revokeInvitation` (ADR-0136).

## Consequences

- A principal permitted `iam:org.invite` alone manages members and no
  administrator.
