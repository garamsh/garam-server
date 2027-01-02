# ADR 0501: a person writes to another by themself where `message.send` is asked on the organization

> Status: accepted, built in part
> Date: 2027-01-02

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It supersedes
[ADR-0374](./0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
in part: in decision 4, that a person with no actor is allowed none of
the four actions.

## Context

- garam ADR-0498 has a person of an organization send another a
  message, and decision 4 asks `iam:message.send` on the organization
  for it, which the role of a member holds and an organization can
  forbid.
- The system policy `user-acts-through-a-bot` forbids a person who names
  no actor `iam:message.send` on any resource, so the policy service
  would deny every such send.

## Decision

1. **The system policy lets a person with no actor through for
   `iam:message.send` asked on an organization, and for nothing else.**
   Asked on a bot or a team the action stays a bot's, as do the three PC
   actions on any resource. Roles and an organization's forbid decide
   the send from there.
2. **Messages between two of an organization are rows of their own**,
   `direct_messages`, which `platform/internal/directmessage` keeps,
   rather than rows of the bots' queue or of `org_messages`.

## Alternatives rejected

- **A new action for writing to a person.** garam ADR-0498 names
  `iam:message.send`, and a second action would need a role and a
  guardrail of its own for an organization that already forbids the
  first.
- **Asking nothing of the policy service for a person.** An organization
  could then not forbid it.

## Consequences

- An organization's forbid of `iam:message.send` that names no resource
  stops people writing to people as well.
- A policy trial and the explanation of a person's permissions still
  refuse `iam:message.send`, on an organization too, as both read the
  action alone (`only_through_a_bot` in
  `policy/crates/decision/src/engine.rs`, used by `policy_trial.rs` and
  `policy_permissions.rs` of `policy/crates/server/src`).
- Built so far: a person's messages to a person. What a bot sends and is
  sent, the list of recipients and the Inbox rows are unbuilt.

## Signs the decision was wrong

- A route asks `iam:message.send` of a person on an organization for
  something other than writing to one of its people.

## Note, 2027-01-02

What a bot sends and is sent, and the list of recipients, have been
built since. The Inbox rows are unbuilt
([messaging.md](../messaging.md) §A message between two people).
