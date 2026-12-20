# ADR 0272: The desktop and the console show the Store as a shop window, a product, an order and my orders, and an organization's products read from the platform

> Status: accepted; amended by
> [ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md) (the console's Store is at the sidebar's foot)
> Date: 2026-12-13

Decided for garamsh/garam#2810, to mockup 9, on the API of
[ADR-0266](./0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md)
and
[ADR-0267](./0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md).

## Context

- The console and the desktop have no screen for the Store. The desktop
  has a Products and an orders screen that read the local hub, which is
  not where an organization keeps its products now (ADR-0266).
- The desktop's organization data comes from the organization's server
  ([ADR-0261](./0261-the-desktop-shell-is-a-rail-of-spaces-a-drill-down-list-column-a-tab-bar-and-a-floating-chat-dock.md)),
  through the account the person signed in with.
- The API holds no process chain on a published product, no count of a
  maker's orders or members, no turn state on an order, no kind filter
  and no duration (#2836); the mockup shows some of these.

## Decision

1. **The Store is a place on the rail, for the person and not for an
   organization.** The console rail and the desktop rail carry a Store
   icon beside the organizations; it opens the shop window and does not
   change the organization the person is in.
2. **The Store has four screens.** The shop window (a search and a card
   for each published product, with its cover), a product (introduction,
   maker, and Order), an order, and my orders (steps, the conversation
   with the maker, the result, and asking for changes or withdrawing).
   The console routes them under `/console/store`. Both put Browse and
   the person's orders, each with its state, in the list column and the
   shop window, a product or an order beside it.
3. **An order names who it is for.** The form offers, as chips, the
   person, each organization they may order for (`iam:product.order`
   allowed) and each of their own active bots; no payment is asked.
   An organization that denies it, or a bot of someone else, is left
   out. A read that fails any other way is said in the form, which still
   orders in the person's own name. Sending it places the order on the
   platform and opens it.
4. **An organization's Products screen on the desktop is the maker's
   side.** It reads `/orgs/{org}/products` and the received orders: a
   product picker, a work board (each process with its items, an item
   marked done), the received orders with a reply to the orderer, and
   the promotion with Save and Show in the Store. It replaces the
   screen that read the local hub; the hub's own product and order
   services stay until a notification that opens an item has another
   place to go.
5. **The desktop core reads the platform, the frontend holds no copy.**
   The Go core calls the platform with the signed-in account; a cover
   comes back as a data URL, and the console serves a cover through an
   authenticated route since the image needs the session.
6. **What the API does not hold is not drawn.** The screens show no
   process chain, no maker counts, no "your turn" state, no kind filter
   and no duration until the API holds them (#2836).

## Consequences

- Both clients speak the same API, so an order placed on one is read on
  the other.
- The desktop keeps two product code paths until the hub's are removed;
  the removal is its own issue.
- The Store is shown to a person with no organization.

## Signs the decision was wrong

- People look for the Store inside an organization, which would mean it
  belongs in an organization's menu as well as on the rail.
- Makers need to see orders on the board and not in a list, which would
  mean the Orders tab folds into the work board.
