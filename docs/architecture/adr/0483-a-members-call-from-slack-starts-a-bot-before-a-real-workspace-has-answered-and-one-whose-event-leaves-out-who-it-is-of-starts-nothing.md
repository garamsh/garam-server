# ADR 0483: A member's call from Slack starts a bot before a real workspace has answered, and one whose event leaves out who it is of starts nothing

> Status: accepted; amends
> [ADR-0485](./0485-garams-slack-app-is-turned-on-for-a-company-once-a-workspace-of-garams-own-has-answered-what-slacks-documents-leave-out.md)
> (the third bullet of its decision: what #634 waits for)
> Date: 2027-01-02

## Context

ADR-0485 merges the Slack app's code before a real workspace has answered
what Slack's documents leave out, and has one part wait all the same: that
a linked member's call starts a bot, until two answers are written. They
are what an event's `team` is, and whether both events of a mention say by
`is_ext_shared_channel` that a channel is shared with another company.

Those answers come only from a deployment that has the code, and the same
record already keeps `slackApp` to garam's own test organization until they
are written. So the wait protects nobody, and keeps the part that the two
answers matter to from being tried on that workspace.

## Decision

- **The part that starts a bot merges too, and waits for no answer.**
- **An event is a member's call only where it says both itself.** One that
  has no `team`, or another than the workspace's, one that has no
  `is_ext_shared_channel`, and one that has it in a shape that is no
  boolean start nothing and keep no word. A test holds each.
- `slackApp` stays in the providers file of a deployment for garam's test
  organization alone until each answer of ADR-0478 decision 17 is written.
  That decision of ADR-0485 stands, and so does the rest of it.

## Consequences

- Where Slack leaves one of the two out of an event, a member's call there
  does nothing until this code reads it another way. A person of another
  company is never taken for a member.

## Rejected alternatives

- **Reading what is missing from `conversations.info` as the event comes**:
  Slack waits three seconds for the answer to an event, and it is committed
  before garam answers (ADR-0478 decision 3).
