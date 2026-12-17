# ADR 0236: An order on a published product is an item at its first process, and is delivered to its orderer when the item is done

> Status: accepted
> Date: 2026-12-12

Drafted for #2483, which reserves no number: 0236 is the next free one
on `dev` and in the open pull requests, which hold none after 0234.

## Context

- **What was decided before.**
  [ADR-0234](./0234-a-product-belongs-to-the-organization-it-was-made-in-and-carries-the-promotion-its-manager-publishes-in-the-store.md)
  made a product belong to an organization and be published in the
  Store, and said "Later, people and bots outside may order it". An
  item moves along a product's processes by the rules of
  [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 14: a move wakes the next owner through the hub's
  permission check, and a split joins when its sub-items are done.
- **What #2483 asks.** A bot or another user orders a published
  product; the order is an item at the product's first process and
  moves by the existing rules; the orderer sees its progress and
  receives the result when the last item is done; the Store has an
  API for orders, progress and delivery; intake, progress and delivery
  all go through the hub's permission check.
- **What does not exist.** The desktop opens no inbound connection, so
  a person or a bot of another PC cannot reach this hub; #2501 builds
  the transport. The orderers this PC can serve now are its own
  participants.

## Decision

1. **An order is a record beside an item, not a second kind of item.**
   `orders` keeps the order's identifier, product, the organization of
   the product, the orderer, the title and request, the item that runs
   it and when it was placed. Everything about how far it went is read
   from the item and its moves, so no rule of moving is duplicated and
   a change to the rules of moving changes orders with it.
2. **Only a participant of this PC orders, and only a published
   product takes an order.** The orderer is a participant (the owner or
   a bot, never a group); the bots' `place_order` takes the orderer
   from the calling bot, never from an argument. An unpublished product
   (ADR-0234 decision 5) and a product with no process are refused.
3. **Intake is the owner's act and goes through the check every wake
   meets.** The item is created as the owner, at the first process: the
   first in the order the product keeps its processes that no other
   process names as next, else the first. The wake to that process's
   owner is the owner's hand-off, so the permission check of
   ADR-0219 decision 13 decides it as for any creation: a bot is woken
   as a task, the owner notified, a group through its lead, and a
   hold or a denial reads as the move's own outcome. The orderer needs
   no permission toward the owner of the process: ordering is the
   Store's, and the Store's intake is the owner's.
   The order is kept before its item, under the identifier the item
   takes, so that a write that fails leaves no item without an order;
   where the item cannot be made the order is forgotten again.
4. **Progress is what the item's moves reached.** An order is `open`
   while its item is, `delivered` when its item is done and `withdrawn`
   when its item or product is gone and no result was kept. It lists
   its steps, each a process reached with who moved it and when, named
   as the product names the process now.
5. **Delivery is the item's content, kept the first time it is read
   done.** The result is the content of the item as the last process
   left it; it is stored with the time it was first read done and is
   not changed by later edits to the item or the removal of the product.
   Removing a product from the page first keeps the delivery of every
   order of it whose item is done and not yet read, so that the removal
   does not turn a finished order into a withdrawn one.
   Reading is delivery: nothing is pushed, since the orderer is on this
   PC and reads through `read_order` or the Store.
6. **Whoever reads sees only their orders; the owner sees all.** An
   orderer lists and reads the orders it placed, and another's is
   answered as none. The page, which is the owner, reads the orders the
   current organization's products received, and any order by its
   identifier.
7. **The page's bindings are `StoreService.Orders`, `Order` and
   `PlaceOrder`; the bots' tools are `place_order`, `list_orders` and
   `read_order`.** `Orders` lists what the current organization's
   products received; `PlaceOrder` places an order as the owner. The
   tool answers leave the request and result out of a list.

## Consequences

- An order needs no process of its own: a product whose processes
  change keeps its running orders, and an order shows only the
  processes its item went through.
- A result is the last content of one item, so a product that wants to
  deliver more than text delivers a document the content names.
- Orders from people and bots outside this PC, and delivery to them
  over the connection, are not built; the order record and the intake
  rules above are what #2501's transport will call.

## Signs the decision was wrong

- Orders need a state the item cannot show, such as a cancellation by
  the orderer or a refusal by the manager, which makes the record and
  the item disagree.
- Reading as delivery proves too late: orderers want to be told, which
  needs the push the transport brings.
- The first process by head-of-flow picks the wrong one for products
  whose processes loop, and managers want to name the entry.
