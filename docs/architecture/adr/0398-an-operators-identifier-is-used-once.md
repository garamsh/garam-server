# ADR 0398: An operator's identifier is used once

> Status: accepted; supersedes in part ADR-0124 (that registering a
> deleted cluster manager's identifier again rejoins the pair)
> Date: 2026-12-23

## Context

An operator's identifier is the organization's to choose and is half of
its GRN (ADR-0045), and garam names an operator by that GRN wherever it
keeps something about one. Deleting the record freed the identifier for
a later registration. A bot's identifier is already used once
(migration 000190), so two kinds of principal followed two rules.

## Decision

1. **An operator's identifier is used once.** A GRN that has been
   registered registers no other operator, in the same organization or
   in one later created under the same name.
2. **The schema holds it.** `operator_identifiers` keeps every GRN
   registered. A row of `operators` takes its GRN as it is written, and
   neither the operator's deletion nor its organization's gives one
   back (migration 000191).
3. **One answer.** A registration under a taken identifier is 409 with
   the same text whether or not an operator stands under it.
4. **What the upgrade takes.** The GRNs of the operators there are, and
   every operator GRN another row names. An identifier no row names
   cannot be found and is not taken.

## Alternatives rejected

- **Freeing the identifier once nothing names it.** Every table that
  gains a column naming an operator would have to join the check, and
  what is kept outside the database is not in it.
- **garam drawing the identifier.** The operator is configured with it
  before it is registered (ADR-0045).

## Consequences

- An operator deleted and set up again takes a new identifier, and its
  configuration names the new one.
- A control service whose cluster manager was deleted stays without
  one. A pair is registered again under new identifiers.
- The table grows by one row for each operator ever registered.
- Migration 000191 waits for writes to `operators` and fails without a
  change where it does not get the lock.

## Signs the decision was wrong

- Organizations often delete an operator only to register it again, and
  a route that replaces a registration in place is owed.
