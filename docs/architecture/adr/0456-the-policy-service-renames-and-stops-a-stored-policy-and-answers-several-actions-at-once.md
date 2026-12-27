# ADR 0456: The policy service renames and stops a stored policy, lists what each says, and answers several actions at once

> Status: accepted; amended by ADR-0462 (decision 1)
> Date: 2026-12-28

garam's contract for the permissions screen (`renameIamPolicy`,
`deactivateIamPolicy`, `testPermissions`, `listIamPolicies`,
`listAuditRecords`) decides the browser operations. This decides what
the policy service does for them.

## Context

- A list carried a policy's name, kind, state and default version, so
  saying what a policy does took a read of each.
- An active policy stopped deciding only by being deleted, which loses
  its versions.
- A trial (ADR-0430) asks one action, needs a text that is not stored,
  and names no policy, so nothing asked what a person is allowed by
  what is in force.
- The audit read had no way to one policy's writes.

## Decision

1. **`ListPolicies` asked for bodies carries each default version's
   body, when the policy last changed and who wrote the default
   version.** It asks `iam:policy.read` on the organization, the right
   `GetPolicy` asks. A version appended counts as a change. A list not
   asked for them is as it was.
   A gRPC client takes 4 MiB, so an answer with bodies carries none of
   a document's access policy and stops adding bodies at 3 MiB;
   `GetPolicy` reads what it leaves out.
2. **`RenamePolicy` and `DeactivatePolicy` are writes.** Each asks the
   roles a link names and the action of the kind: `iam:policy.update`
   for a guardrail, `iam:permit.write` for a `permit`,
   `iam:policy.attach` to rename a role link and `iam:policy.detach` to
   stop one. Both refuse a policy under an identifier reserved to the
   platform, and a call with no writer. A deactivated policy is a draft
   with its versions and its default, and activating it brings it back.
   Each is recorded in the transaction of the write, as `renamed` or
   `deactivated`; a call that changes nothing records nothing.
   Deactivating checks no expected version and not that an
   administrator is left, as deleting does not.
3. **`TestPermissions` answers 1 to 20 actions for one person or bot on
   one resource**, by the stored policies, and, with a draft, also with
   the draft in force. It stores no policy. `TryPolicy` is unchanged.
4. **Without a draft the writer holds `iam:policy.create`**, what saving
   a new guardrail asks; with one, what saving it asks, as a trial does.
   The resource and the subject are held to ADR-0430's decision 3, and
   so is every entity a draft and the policy it replaces name. A missing
   context value leaves that action undecided. A context key another
   action of the request declares is not sent with an action that does
   not.
5. **A writer who holds `iam:policy.read` on the organization is told
   which policies today's decision rests on**, by id and, for the
   organization's own, by name. Another writer is told none. This
   amends ADR-0430's decision 5 for `TestPermissions` alone.
6. **Each action answered is a trial's record, and each answer for a
   bot's owner another**, all written before anything is answered.
   Without a draft both decisions of a record are today's, since a
   binary that predates this reads neither column as empty.
7. **`ListAuditRecords` with a policy reads that policy's writes
   alone**, no denial and no trial.

## Consequences

- Stopping a guardrail widens what is allowed, under the right that
  writes its next version.
- A test of 20 actions about an owned bot writes up to 40 rows of the
  organization's 10,000 trial records.
- A platform that predates these writes reads their outcomes as words
  it shows as they are.

## Signs the decision was wrong

- Testers fill an organization's trial records and lose the trials of
  unsaved policies.

## Options considered

- **Widen `TryPolicy`** to many actions and no text. Its answer has one
  decision pair and no policies, and the platform built on it reads
  that shape.
- **A record of its own kind for a test.** A rolled back service would
  not read it.
