# ADR 0284: An organization sets the limits on the orders its products receive, and the platform sets none

> Status: accepted
> Date: 2026-12-14

Drafted for #2833. It extends
[ADR-0267](./0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md),
which let anyone signed in place an order on any published product with
no bound, and
[ADR-0275](./0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md).

## Context

A maker receives an unbounded number of orders, and a signed-in person
can place an unbounded number on any maker's board, which is a spam
surface (the review of #2834). #2833 asked that received orders be
counted on the maker's plan and the limit enforced. The owner decided
(2026-12-13, garamsh/discussions#10 §3) that garam does not limit the
orders a maker receives: each organization sets its own limit, and none
is the default. No plan and no number belong to the platform.

## Decision

1. **An organization sets two limits** on `orgs`, both unset until it
   sets them (migration 000132): `orders_per_month`, how many orders its
   products receive in a calendar month, and `orders_per_person_day`, how
   many orders one person places against its products in 24 hours. A
   limit is a whole number from 1 to 1,000,000, or none. The platform
   sets neither, and an organization that sets none takes every order.
2. **Received orders are counted per calendar month in UTC,** from
   `store_orders.maker_org_grn`. A withdrawn order still counts: it was
   received, and letting a withdrawal give the slot back would let one
   person cycle the limit.
3. **A person's orders are counted against the maker,** from
   `store_orders.placed_by_grn` and `maker_org_grn` over the last 24
   hours. What a person places with another maker does not count against
   this one.
4. **Placing past a limit the maker set is refused with 429
   `resource_exhausted`,** code `order.place_limit` for the person's day,
   checked first, and `order.receive_limit` for the month. Nothing is
   created. A maker with no limit is not counted at all.
5. **The count and the insert are one decision.** `Place` takes a
   transaction advisory lock per person and maker, then per maker, before
   counting, so two placements at once cannot both pass a limit.
6. **A maker reads and sets its limits** at `GET` and `PUT
   /orgs/{org}/product-limits`: reading takes `iam:product.read` and
   answers the limits, the orders received this period and the period's
   bounds; setting takes `iam:product.manage` and replaces both, a limit
   left out being removed. The console shows the usage on the Products
   screen, says when the month is full and lets a manager set the
   limits; a refused placement shows its own copy.

## Consequences

- No operator sets a number for an organization and no plan catalogue
  exists; a billing decision, if one comes, adds its own record.
- A person placing for an organization or a bot is counted as the
  person.
- An organization lowering a limit below what it already received
  refuses new orders at once and removes none.

## Declined

- **A plan with limits the platform sets** (Free 100 a month, Team 1000,
  30 a day for a person, the first draft of this record). The owner
  decided against any limit of the platform's.
- **Counting a bot's time on an order.** Nothing measures it today, so
  the limits count orders only. It is filed as #2873.
- **A rolling month.** A calendar month is the period a maker can name
  and the console can print.
