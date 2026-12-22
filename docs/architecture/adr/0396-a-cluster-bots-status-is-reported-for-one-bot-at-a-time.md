# ADR 0396: A cluster bot's status is reported for one bot at a time

> Status: accepted; supersedes in part ADR-0395 (decision 3's one report
> for a process that hosts several bots)
> Date: 2026-12-23

## Context

ADR-0395 decision 3 had a process that hosts several cluster bots report
them all in one request. A cluster bot's report is admitted by that bot's
execution token and credential, at the epoch its assignment is on, in the
transaction of its own write (ADR-0280). No credential speaks for two
bots, so one request for several would need either several credentials in
one request, each admitted apart, or one credential trusted for another
bot.

## Decision

A report on the machine listener is of one bot. A process that hosts
several sends one for each, by that bot's own credential and at its own
epoch. The rest of decision 3 stands: `working` is added, under the same
fence.

## Consequences

The fence of ADR-0280 is unchanged. A process with many bots makes as
many requests as it has bots. A report that repeats the last within ten
seconds writes nothing (ADR-0278).

## Signs the decision was wrong

The reports of the bots of one process are a load on the listener or the
database that shows beside its other requests.
