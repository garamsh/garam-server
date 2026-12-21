# ADR 0275: An order carries attached documents and result files, a product carries a kind and a duration, and the Store shows how it is made and whose turn an order waits for

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (the bot's product permit is the worker role rather than a system
> permit) and
> [ADR-0377](./0377-the-registered-bot-credential-the-opaque-bot-token-and-the-unbound-service-token-are-removed-and-the-delegated-token-is-a-bots-one-credential.md)
> (a bot places no order and reads none)
> Date: 2026-12-13

Decided for garamsh/garam#2836, #2843 and #2844, to mockup 9, on the API
of
[ADR-0266](./0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md)
and
[ADR-0267](./0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md),
and on the screens of
[ADR-0272](./0272-the-desktop-and-the-console-show-the-store-as-a-shop-window-a-product-an-order-and-my-orders-and-an-organizations-products-read-from-the-platform.md).

## Context

- An order is a title and a request in text, and a result is the
  content of one item. The mockup shows an order with documents attached
  and a result of files (ADR-0267 §Consequences left them out).
- A product has no kind and no duration, so the shop window cannot be
  filtered by kind and a card cannot say how long the work usually takes.
- A published product's page lists neither the processes it passes
  through nor what the maker organization is, and an order does not say
  whose move it waits for.
- ADR-0272 left the desktop's hub-backed product and order services for a
  notification that opens an item and for the waiting count.
- The platform keeps a cover as bytes in its own database, and a
  deployment does not have to run a separate file store to keep orders.

## Decision

1. **A file is kept as bytes behind the `product.Market` interface.** The
   platform keeps an order's files in `store_files`, in the same database
   as the order, the way it keeps a cover, and nothing outside
   `platform/internal/product/postgres` knows where the bytes sit. A
   deployment that wants another place for them implements the same
   interface with an address and credentials taken from configuration;
   no vendor's name or client is compiled into the platform.
2. **An attached document is uploaded first and attached by the order.**
   A person uploads a file as raw bytes (`POST /store/files?name=`) and
   places the order with the identifiers (`files`). A file not attached
   within an hour is dropped, a person holds at most 10 waiting, and an
   order takes at most 10. A maker hands over a result file the same way
   (`POST /orgs/{org}/product-orders/{order}/files?name=`), at most 20 an
   order unless it is withdrawn, and takes one back; an attached document
   is never taken back.
3. **A file has limits the platform enforces.** At most 8 MiB, a name of
   1 to 200 characters with no path separator and no control character,
   and a media type the platform derives from the extension, from a
   list of the types it takes, and never from what the client sent. An
   empty file, a bad name and one over the count each get a 400 that
   names the limit, a file over 8 MiB gets a 413, and one of a type the
   platform does not take gets a 415. The count of waiting files is
   checked under a lock per person, so two uploads at once cannot pass
   the cap together.
4. **A file is read as a download and is never rendered.** The orderer
   reads their order's files at `/store/orders/{order}/files/{file}` and
   the maker's organization at
   `/orgs/{org}/product-orders/{order}/files/{file}`. Each answers
   `application/octet-stream` with `Content-Disposition: attachment`,
   `X-Content-Type-Options: nosniff`, a sandboxing
   `Content-Security-Policy` and `Cache-Control: no-store`, so a file a
   person made cannot run in the origin that serves it. A file of
   another person's order is answered as not found.
5. **Who may do what is the existing actions.** The orderer attaches to
   their own order; `iam:product.read` reads a received order's files and
   `iam:product.work` hands one over or takes it back; no action is new.
   The three write operations are classified as writes for the feed
   (ADR-0165).
6. **A product has a kind and a duration the maker states.** The kind is
   one of `code`, `docs`, `design`, `ops` and `other`, defaulting to
   `other`; the duration is `durationHours` from 0 to 8760, where 0 says
   the maker states none. Both belong to the promotion, and the shop
   window filters by `kind`.
7. **A product's page shows how it is made and who makes it.** A read of
   one published product answers its `chain` (its processes in the order
   they were added, each with the processes that may follow it) and its
   `maker` (the organization's published products, members and active
   registered bots). The listing leaves both out.
8. **An order says whose turn it is.** `turn` is `orderer` where the order
   is open and the last line of its conversation is the maker's,
   `maker` where it is open otherwise, and `none` once it is delivered or
   withdrawn. Both sides show it: "Your turn" to whoever holds it.
9. **A notified item and the waiting count lead to the organization's
   Products.** The desktop opens the organization's Products on a
   clicked notification, where its board and received orders are, and
   the count beside Store is the open items on its products' boards,
   read from the platform every 30 seconds. The hub-backed
   `ProductService` and `StoreService`, their bindings and their screens
   are removed, and so is the hub's own product and order domain: its
   packages, its tables (dropped by a desktop migration) and the wake of
   an item handed on.
10. **A registered bot works the platform's products as itself.** The
    bot's tools (`list_products`, `read_product`, `list_items`,
    `read_item`, `add_item`, `change_item`, `hand_on`, `finish_item`,
    `place_order`, `list_orders`, `read_order`) call the platform's
    products and orders routes with the bearer of the bot's own
    credential (ADR-0255), so the organization's policy decides each
    call with the bot as principal. A system policy permits the bot
    `iam:product.read` and `iam:product.work` and not `iam:product.manage`;
    an organization narrows it with a forbid. A bot places an order for
    itself and reads only its own. A personal bot has no credential and
    is served none of these tools. When an item reaches a process, the
    platform mails the process's owners, bot owners included, in place
    of the hub's wake.
11. **A file travels to the platform through a route, not a Server
    Action.** The console sends each file as its raw bytes to a Route
    Handler (`/console/store/files` for an order's documents, and a
    route under the order for a result file), which refuses one over
    8 MiB before reading it and passes the rest to the platform; a Server
    Action reads at most 1 MB by default. The order form uploads first
    and places the order with the identifiers it got. The file sizes
    are worded in the catalogue of each language.

## Consequences

- ADR-0267's consequence that attached documents, result files, a kind
  and a duration are not in the API is superseded by this decision, and
  ADR-0272's decision 6 no longer holds for any of them: the screens draw
  all of them.
- Order files live in the platform's database, so a database backup holds
  them and a large number of large orders grows it; moving the bytes out
  is a change inside one package, not to the API.
- A file is read only by download, so a result that is an image is saved
  before it is seen.
- The desktop's count is read from the platform, so it is zero while the
  platform does not answer and for a PC with no organization.
- A notification no longer opens the one item it names; it opens the
  Products of the organization.
- A bot's item work is decided by the platform's policy, not by the
  hub's rules, so an organization can forbid a bot a product action that
  the hub's local rules would have let it do. Items and orders a bot
  made in the hub before this change are dropped with its tables.
- `platform/migrations/000120_store_files.up.sql` adds the columns and the
  table.

## Signs the decision was wrong

- Orders need files over 8 MiB, which would mean the bytes belong in an
  object store behind the same interface.
- Makers ask to preview a result in the page, which would mean a
  separate origin for files.
- People find the maker's turn state wrong where a conversation has no
  maker line yet, which would mean the turn needs an explicit act.
