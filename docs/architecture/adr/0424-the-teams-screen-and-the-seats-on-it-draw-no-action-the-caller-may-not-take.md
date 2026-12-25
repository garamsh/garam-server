# ADR 0424: The Teams screen and the seats on it draw no action the caller may not take

> Status: accepted
> Date: 2026-12-26

## Context

[ADR-0113](./0113-the-console-is-roster-one-policy-shaped-ui-where-people-and-agents-are-members.md)
keeps a denied action on screen as an inactive control that states its
reason. The Teams screen and the seats of
[garam ADR-0394](https://github.com/garamsh/garam/blob/593f0e6d6b153da945f28cb94e01752827420f78/docs/architecture/adr/0394-an-organization-keeps-a-seat-for-a-members-bot-that-either-side-may-start-and-both-agree-to-and-every-bot-shows-which-ai-runs-it-and-where.md)
are drawn once, in garam's design package, for the console and the
desktop alike, and that package draws no inactive control for what a
caller may not do. A seat also has steps for two sides, its keeper's and
a member's, and most callers hold one: inactive controls would be most
of each row's menu.

## Decision

**The shared Teams screen, its seats and the Inbox's seat letters draw
only the actions the caller may take.** A button is not drawn until the
server's answer is in, so none shows and then goes. A check that fails
is no refusal: the action is drawn and the server decides. A read that
fails is said and hides nothing that was read.

This supersedes ADR-0113's "A denied action stays visible" for these
screens. The console's own pages keep it.

## Consequences

A member reads no reason for an action they were not offered. The
screen offers a member their own steps in the same place a keeper has
theirs: applying where a keeper adds a seat.
