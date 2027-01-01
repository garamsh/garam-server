# ADR 0490: Each `serve api` takes four emails at once, of which one organization's are two at most

> Status: accepted; amends
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (decision 8: each `serve api` takes one email at a time)
> Date: 2027-01-01

## Context

ADR-0476 decision 8 has each `serve api` take one email at a time, so
that what a large one costs in memory is bounded. Taking one asks the
sender's name servers for a key, and the sender chooses how slowly they
answer. With one taker, one sender holds up every organization's email.

## Decision

Each `serve api` takes four emails at once, of which one organization's
are two at most. This replaces "one email at a time" in ADR-0476
decision 8. The rest of that decision stands.

## Consequences

- Memory stays bounded, at four of the largest emails instead of one, and
  a replica is given room for that
  ([deployment-needs.md](../deployment-needs.md)).
- A sender whose name servers are slow holds two of the four, and the
  others go on with the rest.

## Signs the decision was wrong

- A replica runs out of memory while it takes email.
- Emails of one organization wait while two others' are slow.
