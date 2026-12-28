# ADR 0241: An organization changes its members by role change, removal, leave and ownership transfer, and always keeps an owner

> Status: accepted; superseded in part by ADR-0436 (decision 2, what
> changing a member's role or removing a member asks);
> amended by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (which action changes, suspends and removes a member), not built
> Date: 2026-12-12

Drafted for #1718. The number follows 0238, the highest on `dev`; 0239
(#2609) and 0240 (#2614) are held by open pull requests.

## Context

- A member could be listed and invited (ADR-0136) but never changed: a
  wrong role, a person who left the team and an owner who hands the
  organization over all had no route. `RemoveMember` existed on the
  store with no caller, and left the member's group and project rows.
- The policy service derives an org role from the `org_members` row
  (ADR-0159), so a changed row is a changed grant once the feed
  delivers it (ADR-0165).
- The issue keeps `Role.Actions` as they are.

## Decision

1. **Four operations.** `PATCH /orgs/{org}/members/{member}`
   (`updateOrgMember`, body `{role}`), `DELETE /orgs/{org}/members/{member}`
   (`removeOrgMember`), `POST /orgs/{org}/leave` (`leaveOrg`) and
   `POST /orgs/{org}/transfer-ownership` (`transferOrgOwnership`, body
   `{to}`).
2. **No role list changes.** Changing or removing a non-owner member
   asks `iam:org.invite` (`ActionMemberManage`, which an owner and an
   administrator hold). Granting ownership, taking it from an owner,
   removing an owner and transferring ask `iam:org.delete`
   (`ActionOwnerManage`, the owner's alone). An administrator therefore
   cannot reach an owner, or make themselves one. The role the check
   was decided against travels to the store, which compares it with the
   locked row and writes nothing where it differs (409
   `failed_precondition`; the caller reads again), so a promotion that
   lands between the check and the write is not demoted or removed on
   an administrator's authority. Leaving asks
   membership only (`iam:org.read`, which every role holds).
3. **Removal is complete in its org.** The `org_members` row and the
   member's group and project memberships of that org go in one
   transaction. Sessions, memberships of other orgs and policies
   attached to the member stand: a policy names the member, not the
   org's membership.
4. **An organization keeps an owner.** Demoting, removing or leaving as
   the only owner is refused, 409 with reason `last_owner`. The store
   takes the org row `FOR UPDATE` and then counts owners, so two owners
   leaving together leave one. A database trigger was not used: it
   could not see the owner count a concurrent transaction is about to
   change without the same lock. A user delete cascades its
   memberships and is not covered; it is used only to undo a
   registration, which has no org yet.
5. **Transfer swaps two roles.** The caller, an owner, becomes what the
   named member was and the member becomes an owner, in one
   transaction; other owners are untouched, and naming oneself is 400 and naming one who already owns is 409.
6. **Each waits for the policy service.** The handlers await the role
   link mark of each member changed and, on removal, the member's mark
   (ADR-0165), so the answer means the new role is in force.

## Consequences

- The console and the CLI (`garam members update|remove`,
  `garam leave`, `garam transfer-ownership`, generated) use these
  operations; no screen is part of this decision.
- The 409 reason `last_owner` joins the documented reasons.
- A role that a future change gives only to a new action must decide
  whether the member endpoints follow it.
