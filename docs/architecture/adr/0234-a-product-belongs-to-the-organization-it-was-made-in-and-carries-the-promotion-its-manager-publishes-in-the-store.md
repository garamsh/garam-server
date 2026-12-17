# ADR 0234: A product belongs to the organization it was made in, and carries the promotion its manager publishes in the Store

> Status: accepted
> Date: 2026-12-12

Drafted for #2482, which reserves no number: 0234 is the next free one
on `dev` and in the open pull requests, which hold none after 0233.

## Context

- **What was decided before.** Board #2343's D4 and
  [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 14 made products, with their processes and items, a record
  of the local hub, as chat and documents are, in a release with no
  organization. Their screen sat under Settings › This PC.
- **What the owner decided since** ([discussion 9](https://github.com/garamsh/discussions/discussions/9),
  "garam 첫 판 범위", 2026-12-12, #2460 section 8). Products belong to an
  organization, and with none there are no Products. The organization
  manages them in the Store, a sidebar entry shown only with an
  organization chosen. A Product carries a promotion the Store shows as
  a card: a cover image, a title, a short intro and the organization
  that made it. Later, people and bots outside may order it (#2483).
- **What is built.** A PC joins organizations and keeps the one the app
  works in ([ADR-0225](./0225-a-pc-joins-an-organization-as-a-record-of-its-hub-and-shows-it-one-representative-bot.md)
  decision 4), and that ADR says products "name it by the same
  identifier the join row keeps". The hub still holds the products, and
  the page's Store screen shows them as cards from the hub's data.

## Decision

1. **A product belongs to one organization, the one current when it is
   made, and never moves.** The product keeps the identifier
   `organization.Joined` names it by, with its processes and items,
   which are the product's. Making a product with this PC only chosen
   is refused ("choose an organization to make a product in"). This
   replaces ADR-0219 decision 14's local scope for products; their
   participants, the manager and the owners of processes, stay this
   PC's, as groups do.
2. **What is listed and what is opened.** `Products` answers the
   current organization's products, ordered by name, and none for this
   PC only. A product, its items and their actions are opened by
   identifier in any organization this PC has joined, so an item from a
   notification opens whatever organization is current. `Items` with no
   product reads the items of the joined organizations' products. A
   product of an organization this PC left is kept, hidden and
   answered as "no such product" or "no such item" by every read and
   change, until the PC joins that organization again; leaving deletes
   none of it, which keeps ADR-0225 decision 5.
3. **Products kept before this decision are given an organization
   once.** The migration gives them the current organization, else the
   first one joined. A PC that joined none keeps them with no
   organization, shown to nobody; the first read made with an
   organization chosen gives them that one.
4. **A promotion is four texts the manager writes.** A title of at
   most 200 characters, a short intro of at most 300, an introduction
   of at most 128 KiB, all plain text, and a cover image kept as a
   `data:` URL of a PNG, JPEG, WebP or GIF of at most 512 KiB whose
   bytes are of the type it says. SVG is refused because it carries
   script. Each is empty until written, and the card's organization is
   the product's.
5. **Publishing is the manager's decision, and the Store shows a card
   that is whole.** `Publish` needs a promotion title and short intro
   and at least one process, since the first process takes the orders
   of #2483. A published product's title and short intro are not
   cleared, and its last process is not removed, until it is
   unpublished. The owner and the product's manager, a group acting
   through its lead, publish, unpublish and write the promotion; bots
   do not, and `list_products` tells a bot each product's organization
   and whether it is published.
6. **The page's bindings are `ProductService.SetPromotion`, `Publish`
   and `Unpublish`**, each answering the product, beside the existing
   ones: `Products` and `CreateProduct` keep their shape and now work
   in the current organization.

## Consequences

- Publishing is a flag the hub keeps. Nothing leaves the PC and the
  Store shows what the hub holds until orders arrive over the
  connection #2483 and #2501 build; this ADR does not decide how an
  outsider reads a published product from a PC that may be off.
- The one SQLite database holds every joined organization's products
  side by side, so leaving and joining again loses none of them.
- A product's manager is this PC's participant: another PC joined to
  the same organization does not see the product until a decision
  shares them.

## Signs the decision was wrong

- People expect a colleague's PC joined to the same organization to
  list the same products, which needs the products in garam rather than
  on one PC.
- A cover image over 512 KiB is a common wish, or an image kept in the
  database makes it too large or slow.
- Managers want to publish the same product to more than one
  organization.
