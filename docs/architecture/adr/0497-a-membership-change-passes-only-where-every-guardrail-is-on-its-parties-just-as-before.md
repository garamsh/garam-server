# ADR 0497: a change of who is in what passes only where every guardrail is on its parties just as before

> Status: accepted, built
> Date: 2027-01-01

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It supersedes
[ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
in part: in decision 5, when putting in, taking out and deleting ask for
`iam:org.delete`.

## Context

- ADR-0473 decision 5 asks where a `forbid` that may match a party now
  is certain not to match after the change.
- A condition on who the party is may be joined to one on the action,
  the resource or the context, which are left open. After the change
  such a `forbid` may still match, and match less than before.

## Decision

1. **Where a `forbid` may match a party now, the change passes only where
   what is left of the `forbid`, evaluated in part, is the same for that
   party before and after.** Anything else takes `iam:org.delete` by
   role. A `forbid` that is certain not to match now asks nothing.
2. **A `forbid` whose evaluation fails may match**, since the decision
   denies on an error.

## Alternatives rejected

- **Asking which of two residuals is narrower.** It is a question about
  two conditions, and a wrong answer passes a loosening.

## Consequences

- A change that puts a party under more of a `forbid` than before also
  takes the Owner's evidence.
- A team or a project that no condition of a `forbid` reads is entered
  and left as before.
