# ADR 0267: The Store lists published products, and an order is an item on the maker's board placed for a person, an organization or a bot

> Status: accepted
> Date: 2026-12-13

Decided for garamsh/garam#2819 and the received orders of #2818, under
the owner's decisions in
[#2809](https://github.com/garamsh/garam/issues/2809) and mockup 9. The
desktop's orders are
[ADR-0236](./0236-an-order-on-a-published-product-is-an-item-at-its-first-process-and-is-delivered-to-its-orderer-when-the-item-is-done.md)'s;
this holds the same words on the platform.

## Context

- ADR-0266 gives an organization products with a promotion and a
  published flag. Nothing yet lets anyone else see a published product
  or ask for it.
- The orderer is a person, who may order for themself, for an
  organization they belong to, or for a bot of theirs. There is no
  payment. The owner's decision is that what the maker spends is counted
  on the maker's plan; the platform has no plan metering yet, so this
  decision records the maker organization and counts nothing
  (garamsh/garam#2833).

## Decision

1. **The Store is every published product.** Any signed-in person lists
   them (with a search over the title, short intro and organization
   name), reads one with its introduction, and fetches its cover. A
   product that is not published is not found, whoever asks.
2. **An order is a record and an item.** Placing it creates, in one
   transaction, an item at the product's first process (the first no
   other process names as next, else the first) holding the request, and
   the order that points at it (migration `000115`). A product with no
   process takes no order.
3. **An order is placed in a name the caller may speak for.** Their own;
   an organization they are a member of and hold `iam:product.order` in
   (owners and administrators); or an active registered bot they own.
   Anything else is refused as invalid. The order records the maker's
   organization, which is the one a count on its plan reads.
4. **Delivery is the item's content when it is done.** Finishing the
   item sets the order delivered with that content as its result, in the
   same transaction. The orderer reads it from the order; nothing else is
   sent.
5. **Asking for changes reopens the work.** On a delivered order, the
   orderer's ask is a line of the conversation, the order opens again and
   its item is open again where it was done, with a recorded move.
6. **An order is withdrawn while it is open.** A delivered order is not;
   changes are asked for. A withdrawn order takes no more words. The
   withdrawal changes the order and not the item: the maker's item stays
   on the board with its request until the maker finishes or removes it,
   and finishing it delivers nothing, since the order is withdrawn.
7. **Each side sees its own.** The orderer reads the orders they placed,
   whatever name they placed them in, with the places the item has been
   and the conversation. The maker's organization reads the orders of
   its products with `iam:product.read` and writes to the orderer with
   `iam:product.work`; another organization's order is not found.
   Every member holding `iam:product.read` reads a received order's
   request, result and conversation, including an order placed for
   another organization or a bot, and any member holding
   `iam:product.work` writes to the orderer: speaking to the customer is
   a member's right and does not need the item's owner or manager, who
   alone move the item. The orders an organization or a bot has placed
   are read by the person who placed them and by no other member of the
   ordering organization; showing them to its administrators is the
   Store screens' to decide (#2810).
8. **An order outlives what it points at.** Removing the product or the
   item leaves the order, with the product's name as it was, so the
   orderer keeps their record; asking for changes then is refused because
   the maker no longer keeps the work.

## Consequences

- Counting orders against a plan limit, and a bot's time spent on an
  order, are not here: the order records the maker organization, which is
  what the plan counts, and the metering is its own work.
- The orderer is told nothing but through the order they read.
- Any signed-in person may place orders without limit until the plan
  counts them (#2833).
- An order carries a title and a request in text. A document attached to
  an order, result files, a kind filter and a duration, which the Store
  mockup also shows, are not in the API (#2836).

## Signs the decision was wrong

- Makers deliver work that is not one item's text, which would mean a
  result of files and not a content.
- Organizations want members without `iam:product.order` to order for
  them, which would mean ordering is a member's right and the
  organization's say sits elsewhere.
