# ADR 0430: The policy service tries an unstored policy with its own decision path, and records the trial apart from denials

> Status: accepted
> Date: 2026-12-26

garam ADR 0441 decides the browser operation. This decides what the
policy service does for it.

## Context

- A check (ADR-0427) says what a save would refuse, not what the policy
  would decide.
- A decision reads an organization's entities, so a trial open to any
  GRN would tell its writer what exists and who is in what.
- The audit's reader refuses a record of a kind it does not know, so a
  new kind in `audit_records` would fail every read after a roll back.

## Decision

1. **`TryPolicy` is a gRPC call of the write surface**, made by the
   platform naming the writer. It stores no policy. The service asks
   what a save would: `iam:policy.create` or `iam:policy.update` for a
   guardrail, `iam:permit.write` for a permit.
2. **The text is checked first**, as `CheckPolicy` checks it. With a
   problem, the problems are the whole answer and nothing is recorded.
3. **Only what the writer can see is answered.** The resource is an
   entity of the organization that the writer is allowed the read action
   of its kind on: organization, team, project, policy, operator,
   installation, bot or document. Another kind is not tried against. A
   person holds the organization's `iam:org.read` by role, asked of the
   role links alone, and the writer is allowed `iam:org.member-list`. A
   bot is one the writer is allowed `iam:bot.read` on. A replaced policy
   is the organization's and of the same kind. Every other case is one
   `NOT_FOUND` with one message.
4. **A missing value is named, not decided.** `context.tool`,
   `context.site` and `context.secret` are what their actions cannot be
   asked without.
5. **It decides with the code of a question.** A bot is asked about as
   it asks, its owner the subject and itself the actor. `now` reads the
   active policies. `applied` reads the same with the text added, or in
   place of the replaced policy. A side that met an evaluation fault is
   `unknown`. No answer names a policy, and no trial records a denial.
6. **The record is written before the answer**, in `audit_trials`,
   with who asked, what about, the replaced policy and both decisions,
   without the text or the context. Identical trials of an hour are one
   row with a count, an organization holds at most 10,000 live rows,
   and a row is removed 90 days after its last trial or with its
   organization. A trial that cannot be written is `UNAVAILABLE`.
7. **The read merges the two tables by id**, which both draw from one
   sequence, and answers a trial as kind `trial` with outcome `tried`.
8. **The platform shares the check's bound** of 60 a minute for each
   person, refused questions included.

## Consequences

- A binary that predates the table reads and counts what it did before.
  Once a trial exists, a platform or console that predates the kind
  cannot map it, so those roll back with the policy service's read in
  mind: the platform is not rolled back below this while trials are
  held.
- A trial costs the reads of two decisions and one write.

## Signs the decision was wrong

- Writers need to try against kinds of resource that have no read
  action.

## Options considered

- **A third kind in `audit_records`.** A rolled back service would fail
  every audit read.
- **Record after answering, as a denial is.** A lost record would be a
  trial nobody can see was made.
