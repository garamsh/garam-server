# ADR 0266: An organization keeps products with processes and a board of items, and shows a promotion in the Store

> Status: accepted
> Date: 2026-12-13

Decided for garamsh/garam#2818, under the owner's decisions in
[#2809](https://github.com/garamsh/garam/issues/2809) and mockup 9. The
desktop already holds the same model for a person's own products; the
platform holds it for an organization, and the words stay the same.

## Context

- A desktop product is a manager, processes (each with an owner and the
  processes that may follow it), items that move along them, and a
  promotion the Store shows. The platform had none of it, so an
  organization had nowhere to keep what it makes.
- An organization's data is checked by the organization server
  ([#2481](https://github.com/garamsh/garam/issues/2481)): who may read,
  work on or manage it is decided by role and membership there, not by
  the screen.

## Decision

1. **A product belongs to one organization.** It has a name, a manager
   (a member), processes, items, a promotion and a published flag.
   Deleting the organization deletes them (migration `000114`).
2. **A process has an owner and says which processes may follow it.** None
   means the item is finished there; one means a chain; several mean a
   branch the owner chooses from. A process cannot name itself, and a
   process another names as next cannot be removed.
3. **An item is open, waiting or done.** Handing it on to the processes
   named opens it there; handing it on to several splits it into
   sub-items and the item waits; the last sub-item done opens the parent
   again. A move is recorded with who made it and where it went.
4. **Three actions decide who may do what, each granted to roles.**
   `iam:product.read` and `iam:product.work` go to every member,
   `iam:product.manage` to owners and administrators; no machine
   identity holds any of them. Working on an item is further limited to
   its process's owner (a member, or a member of the group that owns it)
   and the product's manager, and an administrator holding
   `iam:product.manage` may act for either.
5. **The promotion is a title (200 characters), a short intro (300), an
   introduction (128 KiB) and a cover (PNG, JPEG, WebP or GIF, 512 KiB,
   never SVG).** The cover is kept as its bytes and served from its own
   path with `nosniff` and a sandboxing content-security-policy.
6. **A product is published only with a promotion and at least one
   process**, and its promotion and processes cannot be emptied while it
   is.
7. **The console shows it under Products in the organization's menu**:
   a list, and a page with Work (a column per process) and About (the
   promotion, the cover, and showing it in the Store).

## Consequences

- The Store and orders ([#2819](https://github.com/garamsh/garam/issues/2819))
  read what is published here and the board an order lands on.
- A group that owns a process is read at the moment of the check, so a
  member added to it works on its items from then on.

## Signs the decision was wrong

- Organizations ask for an item to be worked by someone who is neither
  the owner, the manager nor an administrator, which would mean a
  fourth way to name a worker.
