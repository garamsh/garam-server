# ADR 0366: Suspending a member sets their access aside with the role kept, and an organization keeps one owner who is not suspended

> Status: accepted
> Date: 2026-12-21

Decided by Theo on 2026-12-21, Cupa's confirmation pending. Drafted for
the review of #147, which asked for suspend in the members table
(#139). The contract is garam ADR-0366 (`suspendOrgMember`,
`resumeOrgMember`, `Member.suspendedAt`, `Member.invitedBy`,
`suspend_self`).

## Context

- **An admin had two tools for a member who should stop: remove them,
  or demote them.** Removing deletes their teams, projects and
  registered bots (ADR-0309), so a person who is away, or under
  investigation, loses everything they would come back to. Demoting
  keeps access.
- **Access reaches the policy service by three paths** (authz.md
  §Role links): the member's role link, their place under the
  organization's members and under their teams and projects, and, for
  a registered bot, the worker and owner links (ADR-0351). A change
  that stops one path leaves the others open.
- **The last-owner rule counted rows.** An organization whose only
  other owner was set aside would pass it and have no owner who can act.

## Decision

1. **Suspension is a timestamp beside the role.** `org_members` gains
   `suspended_at`; the row, the role, and the member's teams and
   projects stay. Suspending a suspended member keeps the first time;
   resuming clears it.
2. **A suspended member holds no access by any of the three paths.**
   Migration 000176 makes `policy_role_link_state` answer nothing for
   them, takes their `Iam::OrgMembers` parent and their team and
   project parents from `policy_entity_state`, and makes
   `policy_bot_link_state` answer no worker link and no owner link for
   a registered (`reg-`) bot whose owner is suspended in that
   organization; such a bot's own `Iam::OrgMembers`, team and project
   parents go too, so its delegation is cut and it loses its authority
   with them. A trigger on `suspended_at` marks the member's role link
   and `Iam::User`, and each of their registered bots' `Iam::Bot` and
   `Iam::BotLink`, so the feed carries the change as it carries a
   removal. Resuming marks the same and brings every path back.
3. **An organization keeps at least one owner who is not suspended.**
   Demoting, removing or suspending an owner is refused as
   `last_owner` when no other owner is active; a suspended owner does
   not count, and ownership is not transferred to a suspended member.
4. **A member does not suspend themself** (`suspend_self`, a
   precondition failure), and suspending a member needs
   `iam:org.member-manage`, with `iam:org.owner-manage` added for an
   owner, as changing their role does. The write runs under the
   organization's member lock and waits for its marks as a role change
   does.
5. **Who invited a member is read, not stored.** `invitedBy` is the
   creator of the accepted invitation that made the member, found when
   the members are listed; a member who joined otherwise has none.

## Alternatives considered

- **A role `suspended`.** It loses the role the member returns to and
  makes every role comparison know a fourth value.
- **Delete the role link and keep the rest.** Teams and projects still
  grant, so the member would keep what the teams permit.
- **Suspend registered bots as rows of their own.** They would need
  their own resume, and a bot would stay down after its owner was
  resumed; deriving their state from the owner has one switch.
- **Store the inviter on the member.** The invitation already holds it
  and a stored copy can disagree.

## Consequences

- A suspended member's sessions are not ended; their requests are
  refused by the policy decision once the marks are applied, which the
  suspending request waits for up to the usual 5 seconds.
- The audit log records suspending and resuming as `member_suspended`
  and `member_resumed`, written by the trigger that records a role
  change, each with the member's role in both role columns. The
  published `ChangeEvent` enum in garam's `openapi.yaml` names four
  values, so the two reach a reader beyond it until garam's contract
  names them.
- A member list reads one more query for the inviters.

## Signs the decision was wrong

- Admins suspend to end a member's tenure and never resume, which asks
  for removal to keep teams.
- A registered bot of a suspended member is needed to keep working.
