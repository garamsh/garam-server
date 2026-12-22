# ADR 0386: the report garam keeps of a connected cluster is the one it accepted last, whatever its observedAt

> Status: accepted
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

[ADR-0188](./0188-garam-keeps-a-connected-clusters-latest-report-as-untrusted-display-data-and-its-last-contact-from-its-token.md)
decision 1 replaces the kept report only with one observed later, and
answers any other 204 without changing anything.
[ADR-0197](./0197-a-bots-availability-on-a-connected-cluster-is-read-from-the-reports-available-condition-and-aged-by-garams-clock.md)
ages a report by when it arrived.

The cluster connection's REP-5 says the server keeps the report it
accepted last, whatever its `observedAt`. The connector observes again
every ten minutes where nothing changed, and sends the kept observation
again every five. Under decision 1 the second send left `received_at`
where it was, so a healthy bot turned `ReportStale` for about four
minutes in every ten, while `lastContactAt` stayed current. This was
met on a running cluster.

## Decision

1. **A record keeps the report garam accepted last.** Every accepted
   report replaces the row and its arrival, whether its `observedAt` is
   later, the same or earlier. This supersedes ADR-0188 decision 1 as
   to which report is kept; one row per record, what it holds and that
   it goes with its record stand.

## Consequences

- A report sent again renews its arrival, so `ReportStale` means that
  nothing arrived, not that nothing changed.
- Usage events are kept once each by their own key, and a notice is
  recorded on a change of status or reason, so a report sent again adds
  neither.
- A report delayed on its way can replace a newer one until the next
  arrives.
- The column comment in migration 000086 still says the latest
  `observed_at`; an applied migration is not edited.

## Signs the decision was wrong

- A bot's state flips back to an earlier one and forward again with no
  change in the cluster.

## Rejected alternatives

- **Renewing only the arrival of a report observed no later.** It keeps
  a report garam did not accept last, against REP-5, and a connector
  whose clock went back would have its reports dropped.
- **A longer `ReportStaleAfter`.** An unchanged observation keeps its
  `observedAt` for up to ten minutes, and a longer limit would hide a
  connector that stopped for as long.
