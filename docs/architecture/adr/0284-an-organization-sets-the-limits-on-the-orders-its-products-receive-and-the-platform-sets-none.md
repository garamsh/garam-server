# ADR 0284: An organization sets the limits on the orders its products receive, and the platform sets none

> Status: accepted
> Date: 2026-12-14 (bot time added 2026-12-15)

Drafted for #2833 and completed by #2873. It extends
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
is the default. No plan and no number belong to the platform. #2833 also
asked that a bot's time on an order count on the same limits; #2873 added
it once the platform could say where that time is read from.

## Decision

1. **An organization sets three limits** on `orgs`, all unset until it
   sets them (migrations 000132 and 000133): `orders_per_month`, how many
   orders its products receive in a calendar month, `orders_per_person_day`,
   how many orders one person places against its products in 24 hours, and
   `bot_hours_per_month`, how many hours its bots spend on orders in a
   calendar month. A limit is a whole number from 1 to 1,000,000, or none. The platform
   sets none, and an organization that sets none takes every order.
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
   checked first, `order.receive_limit` for the month's orders and
   `order.bot_time_limit` for the bots' hours. Nothing is created. A maker with no limit is not counted at all.
5. **The count and the insert are one decision.** `Place` takes a
   transaction advisory lock per person and maker, then per maker, before
   counting, so two placements at once cannot both pass a limit.
6. **A bot's time on an order is the time its item spends at a process a
   bot of the maker owns,** a registered bot or an agent of the
   organization. The platform already records it: an item is at a process
   from the move that reached it to the move that left it
   (`product_moves`), and one not yet left is there until now, or until it
   was last changed once it is done. Each stay counts, a process an item
   returns to counts again, and only the part inside the calendar month
   (UTC) counts. The owner a process has when the time is counted decides
   whether it is a bot's, and an item waiting at a bot's process is still
   there. An item at several bot processes at once, after a split into
   parallel processes, spends time at each, and the times add up: the
   count is the hours the bots spent, not the hours the item waited. A
   move at the same instant as the one that reached a process leaves it,
   so a stay of no time counts nothing. Nothing is reported by the desktop and nothing new is stored.
   The time is counted in whole minutes and limited in hours. Placing is
   refused once the month's minutes reach the hours set; time that accrues
   after a placement is not cut off, so the limit stops new orders and
   ends no work in progress.
7. **A maker reads and sets its limits** at `GET` and `PUT
   /orgs/{org}/product-limits`: reading takes `iam:product.read` and
   answers the limits, the orders received and the bots' minutes this
   period and the period's bounds; setting takes `iam:product.manage` and replaces both, a limit
   left out being removed. The console shows the usage on the Products
   screen, says when the month is full and lets a manager set the
   limits; a refused placement shows its own copy.

## Consequences

- No operator sets a number for an organization and no plan catalogue
  exists; a billing decision, if one comes, adds its own record.
- A person placing for an organization or a bot is counted as the
  person.
- The bots' time is a measure of how long an order's item waits at a
  bot's process, not of the bot's compute; a process a bot owns but a
  person works counts too.
- An organization lowering a limit below what it already received
  refuses new orders at once and removes none.

## Declined

- **A plan with limits the platform sets** (Free 100 a month, Team 1000,
  30 a day for a person, the first draft of this record). The owner
  decided against any limit of the platform's.
- **A report of a bot's time from the desktop or the presence.** The
  moves already say when an item reached and left a bot's process, and a
  report would add a second clock that can disagree with the first.
- **Counting only the time an item is open.** The moves do not say when
  an item waits, and a state kept for that would be a new record.
- **A rolling month.** A calendar month is the period a maker can name
  and the console can print.
