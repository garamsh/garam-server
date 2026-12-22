# ADR 0400: A declared bot reports its presence with its bot token, and no action is asked of it

> Status: accepted; supersedes in part ADR-0374 (decision 8, for
> `reportBotPresence` alone)
> Date: 2026-12-23

## Context

A bot an organization declares and places holds no execution token and
no credential lineage, so it cannot report itself under the fence of
ADR-0280, and every screen reads it as offline. It holds a bot token, the
one it sends a message with. ADR-0374 decision 8 holds a delegated token
to the action of the route and names `iam:message.send` for presence.

## Decision

`reportBotPresence` takes the bot token as DPoP, delegated or not. It is
for the token's own bot alone: another, one of another organization or a
deleted one is not found. It carries no epoch. No action is asked of the
token, so whether a bot may send does not decide whether it is here.
The proof, the three switches of ADR-0374 decision 2 and the bot's place
are read as on every other route.

## Consequences

A token granted any action can say that its bot is online or at work,
and on which page of the organization; the page's title is still told
only to who may read the page. The scan that holds every other route to
its action names this one as the exception.

## Alternatives considered

Asking `iam:message.send` of the token, as decision 8 does, ties being
here to sending. A new action was rejected: nothing would be granted or
refused by it that the bot's three switches do not already decide.
