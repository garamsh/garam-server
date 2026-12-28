# ADR 0201: garam records a membership change in the change itself and reads send and change events through two routes on `iam:audit.read`

> Status: accepted, superseded in part by
> [ADR-0422](./0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
> (a send event stays until both its organizations are deleted), and
> by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (a change event names who acted and is a row of `org_changes`), not
> built
> Date: 2026-11-29

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2098, which `audit.md` §Open questions listed as three
open points. garam is read at
`0e8134fa92867a3718c86960a9bc81776a14f5e3`.

## Context

`audit.md` named three things left open when ADR-0148 gave the policy
service the record of policy writes and denials:

1. A change the platform itself makes, outside the policy service, has
   no event. The platform decides who belongs to an organization: it
   creates the organization, adds and removes members through
   `AddMember`, `RemoveMember` and `AcceptInvitation`, and holds each
   member's role. Nothing records those.
2. The policy service's record must go with its organization. ADR-0148
   states the rule and left the mechanism. The mechanism is built: the
   policy service's trigger `audit_org_deleted`
   (`policy/migrations/000003_audit.up.sql`) deletes an organization's
   records when its `Iam::Org` entity's document becomes NULL, and the
   platform's policy feed sends a vanished entity as a delete. Nothing
   remains to decide, only to record it.
3. Send events (ADR-0106) are written for every send and read by no
   route; they are "read by the deployment's database holder alone".
   `iam:audit.read` exists (`org.ActionAuditRead`, held by owners and
   administrators) and the policy service's records are read on it
   through `listAuditRecords` (ADR-0176), but no route reads the
   platform's own events on it.

The membership changes are written by several code paths in two
domains, and a later path can be added without anyone remembering the
audit. Role changes have no path yet: the only role is set when a
membership is added.

## Decision

1. **A membership change and an organization's creation are recorded
   by triggers on the tables that hold them.** `audit_change_events`
   takes a row from `AFTER INSERT` on `orgs` (`org_created`) and from
   `AFTER INSERT`, `UPDATE` of `role` and `DELETE` on `org_members`
   (`member_added`, `member_role_changed`, `member_removed`). The row
   is written in the statement's own transaction, so it commits
   exactly when its change does and no path can make the change
   without it, including one built later.
2. **An event holds the organization, the subject, the change and the
   role before and after.** It holds no actor. The subject is the
   user's GRN, held as text so a deleted account's events stay naming
   it; for the organization's creation it is the organization's GRN.
   The two role columns are constrained by the change, so a
   `member_added` without a role after, and an `org_created` with one,
   cannot be written.
3. **The events go with their organization.** The organization is
   referenced with `ON DELETE CASCADE`, as send events' parties are
   (ADR-0106), and `member_removed` is not written for a membership
   that goes because its organization does: the trigger writes it only
   where the organization still exists. The organization's deletion is
   therefore not an event, since there is no tenant for it to belong to;
   the deployment's request log carries it.
4. **Two routes read the platform's events, on `iam:audit.read`.**
   `GET /orgs/{org}/send-events` (`listSendEvents`) answers the send
   events naming the organization as sender or recipient, and
   `GET /orgs/{org}/change-events` (`listChangeEvents`) its change
   events. Both are newest first and paged by `limit` and `offset`
   like every other list. The policy service decides the action,
   current, through the same check every route takes, so an owner or
   administrator reads and a member or another organization's owner is
   answered 403. A server without the store answers unavailable.
5. **Item 2 is recorded as built.** `audit.md` says that the policy
   service's records are removed by its trigger on the organization's
   entity, and no open point remains.

## Consequences

- A membership added, removed or changed through any path is recorded
  without that path's code changing. The cost is a trigger per table,
  which a migration that rewrites either table must keep.
- An owner or administrator reads garam's decisions about sends and
  its membership changes through the API, the browser SDK and the CLI
  (`garam send-events list`, `garam change-events list`), generated
  from the specification.
- An event names what changed and not who asked. A reader who needs
  the actor reads the request log, which names the authenticated
  principal (ADR-0123), and a policy write's actor stays in the policy
  service's record.
- `audit_change_events` is bounded by the organization's size and the
  lifetime of its memberships, and goes with the organization; no sweep
  is needed.
- The console shows neither read. A screen for it is a new visual
  design and goes through the designer.

## Signs the decision was wrong

- A reviewer asks who removed a member and the request log cannot
  answer: an actor is wanted. The way to it is a transaction-local
  setting each store sets before it writes, read by the trigger, and
  that is a decision of its own.
- A change that is not a row of `orgs` or `org_members` needs an
  event: the trigger approach does not extend past those tables and
  the next kind is written by the domain that makes it.
- A read of a large organization's send events pages past the offset
  the list is practical at: a keyset page, as the audit records have
  (ADR-0176), replaces `offset`.

## Rejected alternatives

- **The domain writes the event beside its change, as `RecordSend`
  does.** Each of `AddMember`, `AcceptInvitation` and the paths built
  later would carry the call, and one that forgot would record
  nothing; the send event is the one write a domain makes in another's
  (ADR-0106) because the outcome and the event are one decision, which
  a membership row and its event are not.
- **The policy service records the changes.** Its record is of what it
  decides and writes (ADR-0148). A membership is the platform's data,
  mirrored to the service by the feed, so the service sees it as a
  later entity change and not as the change.
- **An actor column set from the request.** It needs every store method
  that changes a membership to run in a transaction that sets the actor
  first, which is a change to each of them and to the invitation
  acceptance, where the actor is the user themselves. It is the first
  sign above, left until someone needs it.
- **One route for both kinds of event.** The two have no field in
  common beyond their time, and a union would make every client branch
  on a tag the path already carries.
- **Reading the events through the policy service, as the audit
  records are.** The service holds none of them; relaying would add a
  hop and a contract change to read the platform's own database.
