# ADR 0485: garam's Slack app is turned on for a company once a workspace of garam's own has answered what Slack's documents leave out

> Status: accepted; amends
> [ADR-0478](./0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
> (decision 17: what waits for the answers); its decision on #634 amended by
> [ADR-0483](./0483-a-members-call-from-slack-starts-a-bot-before-a-real-workspace-has-answered-and-one-whose-event-leaves-out-who-it-is-of-starts-nothing.md)
> Date: 2027-01-01

## Context

ADR-0478 decision 17 lists what Slack's documents do not say, and has the
first pull request that builds the app wait until a real workspace has
answered each. Slack sends events and sends a person back only to an
address that answers, which this code has to be deployed for. So the code
would wait for answers that only the code can get.

A deployment has nothing of the app until its providers file has an entry
with `slackApp`: no route for events, no sign-in and no connection.

## Decision

- **The code merges before the answers.** What decision 17 lists is asked
  in a workspace of garam's own test organization, on a deployment that
  has this code (#701).
- **`slackApp` is in the providers file of a deployment for garam's test
  organization alone until each answer is written**, as an erratum of
  ADR-0478 or beside its test. Only then may another company connect a
  workspace.
- **A linked member's call starts a bot (#634) only after two of them are
  written**: what an event's `team` is, and whether both events of a
  mention say by `is_ext_shared_channel` that a channel is shared. A
  message is a member's call by these two.

The rest of ADR-0478 stands.

## Consequences

- A wrong guess about Slack is found on garam's own workspace, before a
  company's.
- The code is in every release meanwhile, and turned on by configuration
  alone. Whoever writes a providers file has to know this record, so the
  chart's README says it beside `slackApp`.

## Rejected alternatives

- **Deploying the branch to try it**: a release is made from `dev` alone,
  and the migration would run on a database that `dev` then meets with
  another.
- **Turning it on for companies and watching**: a wrong answer about a
  shared channel would take another company's person for a member.
