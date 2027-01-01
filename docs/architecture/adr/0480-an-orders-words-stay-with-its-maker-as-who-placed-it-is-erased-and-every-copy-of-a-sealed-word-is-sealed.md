# ADR 0480: An order's words stay with its maker as who placed it is erased, and every copy of a sealed word is sealed

> Status: accepted, built; adds to
> [ADR-0479](./0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
> (decision 14)
> Date: 2027-01-01

## Context

ADR-0479 decision 14 names what is sealed that is in plaintext today: what
bots are told, what is declared for a cluster's bot, and the messages of
an order, those under the key of who placed it. Reading the tables found
three things it does not say.

- An order's messages stay with the maker after the account of who placed
  it is erased (ADR-0422), and that person's space key is deleted with the
  account. The maker could not read them any more.
- `bot_declaration_changes`, the log a cluster's connector reads, holds
  the whole object that `bot_declarations` does.
- An order's request and its result are the first and the last thing said
  in the same conversation as its messages. Both are on the order, and a
  copy of each is the text of the item that carries it on the maker's
  board.

## Decision

1. **As an account is erased, what stays of its orders is sealed again
   under the maker's key**, in the transaction that erases the account.
   An order nobody is left to read, as the maker is deleted too, is
   deleted. The deletion of the maker does not wait for the key of who
   placed the order; theirs seals under the maker's. A bot has no key:
   the order it places is under its organization's, and is the maker's
   once that organization is deleted.
2. **`bot_declaration_changes` is sealed with `bot_declarations`**, one
   value in both. What a connector is handed is the same as before.
3. **An order's request and result are sealed with its messages**, under
   the same key and with the same end. The text of an item of a maker's
   board is sealed under the maker's own key.
4. **Not sealed, and named in the list of columns**: the title of an order
   and of an item and the name of a product, which are names, and the
   files of an order and of a product (`store_files.data`).

## Consequences

- An account with many orders takes longer to erase, by one opening and
  one sealing for each text that stays.
- The maker's key opens what a person wrote before they left. The maker
  could read it before too.
- A file of an order is in plaintext in the database until it is moved to
  the store of files, which is no part of this.

## Rejected

| Option | Why not |
|---|---|
| Seal an order under the maker's key from the start | who placed it reads it after the maker is deleted, and the maker's key goes with the maker |
| Seal it under both keys | two forms of one text, to be kept the same in every write, for a case that comes once in an order's life |
| Keep the erased person's key | erasing an account would leave what opens its words |
