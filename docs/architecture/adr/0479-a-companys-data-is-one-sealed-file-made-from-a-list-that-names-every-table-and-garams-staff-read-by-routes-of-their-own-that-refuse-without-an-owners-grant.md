# ADR 0479: A company's data is one sealed file made from a list that names every table, and garam's staff read by routes of their own that refuse without an owner's grant

> Status: accepted, not built; garam-server's part of garam's ADR-0484;
> amends
> [ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
> (decision 9: `unseal` is refused where staff access is offered),
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (decision 3: a piece of a file whose size is not known yet) and
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 1: the list of tables says what a company's data has of each)
> Date: 2026-12-31

garam's ADR-0484 says what an owner can download of their organization,
who is told, and that garam's staff read nothing an owner did not allow.
This record is how garam-server makes the file and how it refuses.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **What an organization has is in many tables**, of the base and of
  Cowork, most of them sealed under the organization's space key. A
  kind added later is easily left out of a file, or put in one where it
  should not be.
- **The object store takes pieces of 4 MiB of a file whose size is known
  before the first** (ADR-0385). The size of an export is known at its
  end.
- **A fresh sign-in is one of the last 10 minutes** (`user.FreshSignIn`),
  asked for deleting an account.
- **garam's operators have a command line and the deployment.** No route
  answers an organization's content to somebody who is not in it.
- **A server cannot hold back who can change it.** What refuses a route
  does not refuse somebody who opens the database with the key.

## Decision

### The file

1. **`platform/internal/orgexport` is a domain of the base**, with its
   store in a package under it. `org_exports` has a row for each: the
   organization, who asked, the state (`preparing`, `ready`, `failed`,
   `canceled` or `deleted`), its size, its sealed key, and when each
   state began. A row stays when its file is gone.
2. **Five operations**: prepare, list, download, cancel and delete.

   | Operation | Who |
   |---|---|
   | prepare | an owner, freshly signed in |
   | download | the owner who prepared it, freshly signed in |
   | list, cancel, delete | any owner |

   - Each reads the caller by `currentUser`, so no token of a bot, an app
     or an operator is taken. Owner is asked by role with the permits
     left out, as for deleting the organization (ADR-0473 decision 3).
   - A sign-in that is too old is refused with the reason
     `sign_in_again`, as for deleting an account. A download that began
     goes on past the 10 minutes. One taken up again asks anew.
   - The file is answered by the route itself, as an attachment that is
     not to be stored. No address of the object store is given out and
     no link opens it without the session.
   - One is `preparing` at a time for an organization, held by a unique
     index, and 3 are begun in 24 hours.
3. **The list of tables says of each what becomes of it here**: `in`,
   with the part of the file it is in, or `out`, with the reason. It is
   the list of ADR-0467 decision 1, and a table with neither fails its
   test.
   - Where one table holds both, the line names the column that tells
     them apart: a page of the organization and a person's own copy, an
     email and one in spam.
   - A second test fills one organization with a value of each kind that
     is its own, makes the file, and looks for each value in it. Every
     `in` value is found, and no `out` value is. A second organization's
     values are in neither.
   - Columns count too: a key, a token, a digest or a hash of a password
     is `out` in a table that is `in`.
4. **Each package writes its own part.** The base declares
   `Part`, which writes what one package has of an organization to a
   writer. Cowork gives its part by the interface of ADR-0467 decision 3.
   `orgexport` reads no table of another.
5. **It is a ZIP that a person can open and a program can read:**

   | In it | As |
   |---|---|
   | `README.txt` | what is in it, what is not, and when it was made |
   | `documents/` | the tree of pages, each in Markdown, with its comments beside it and its files as they were uploaded |
   | `tasks/` | one JSON file for each, with comments, questions and answers |
   | `email/` | one `.eml` for each, made again from what is kept, with its attachments |
   | `organization/` | members, teams, projects, roles, rules, bots and connections by name, in JSON |
   | `records/` | access, changes and sends, one JSON line for each |

   - A page's Markdown is ADR-0299's. A name in the ZIP is made from the
     title and the ID, with no `..`, no separator and no control
     character, and is at most 120 bytes.
   - No CSV is written: a spreadsheet would run a cell that begins with
     `=`.
   - An `.eml` says in a header of garam's that it was made again, since
     the raw email is not kept (ADR-0476).
   - What does not open under its key is named in `README.txt`, and the
     rest is made.
6. **`serve api` makes it, one at a time in a process.** It takes a row
   by a lease of one minute that it renews.
   - It reads in short transactions, a hundred rows each. So the file is
     no picture of one moment, and `README.txt` says from when to when.
   - A process that stopped leaves a lease that ends. The next begins
     anew, and the pieces of the former are deleted. After three it is
     `failed`, and its owner has an Inbox row.
   - At each batch it looks whether it was canceled, and whether who
     asked is still an owner.
   - Nothing is written to a disk or to the store in plaintext.
7. **The file is sealed in pieces of 4 MiB under a key of its own**, by
   ADR-0385's code, and that key under the organization's space key.
   Since the size is not known, a piece is bound to the export, its
   number and **whether it is the last**, in place of the size and the
   count. A file cut short does not open to its end, and is not `ready`.
   - It counts towards no storage of the organization's, so a full one
     can leave. Its limit is what an organization's limits of storage
     come to together.
   - Without an object store the operation answers
     `org_export_unconfigured`, and the page is not shown.
8. **It goes after 3 days**, or at once where it is canceled, deleted,
   or who prepared it is no owner any more. A trigger on `org_members`
   does the last.
   - The key is deleted in that transaction, so nothing opens it from
     then on. The objects are due at once and not seven days later.
   - An organization that is deleted takes its exports with it.
   - **Everybody is told in the same transaction as the act**: a row in
     `org_changes` and an Inbox row for each other owner and
     administrator, at the start and at each download. A download's is
     committed before the first byte. One that cannot be written sends
     nothing.

### Garam's staff

9. **It is offered only where the server's refusal is all there is.**
   `GARAM_STAFF_READERS` names the accounts that are staff, and none
   means that the routes do not exist and the page is not shown. An
   operator sets it once each of these holds in the deployment:
   - only the server's own identity may have the root key open
     something, and no person's;
   - who may change that, or run a program as the server, does so by a
     change another person approved, and the record of it is kept where
     neither can alter it;
   - copies of the database are of sealed rows, and the root key is not
     among them;
   - no log and no trace has a word of an organization's content. A test
     of the server holds that.

   **`garam cowork unseal` is refused while it is set**, since it writes
   content in plaintext. deployment-needs.md has these as a list to go
   through, with who did and when.
10. **`staff_grants` has a row for each time an owner allows it**: the
    organization, who allowed it, the reason, sealed, when it began and
    when it ends. `staff_grant_scopes` has each team or project and each
    of `tasks`, `documents` and `bots` it is for.
    - The end is in the row from the start, 1, 3 or 7 days later. The
      database refuses a row with none or with a later one.
    - A session of an owner makes, changes and ends it, and owner is
      asked as in decision 2, with no fresh sign-in. A change ends the row and makes another. Each is a row
      of `org_changes`, and every other owner and administrator has an
      Inbox row.
11. **Staff read by routes of their own, and one function decides,
    `staffMay`.** The routes are all `GET`, under `/v1/staff/`. The
    caller is an account of the setting that signed in within 12 hours.
    - It reads the grant's row at each request, by the database's clock.
      There is no cache, so an end is an end at the next request. No
      grant, one that ended and one for something else are one answer,
      404.
    - **It asks no policy service and takes no permit.** Nothing that an
      organization or garam writes as a rule opens it, and being staff
      opens no other route.
    - A task is of a team or project where its assignee or who is
      accountable is of it. A page is where it is shared with it. A bot
      is where it stands in it, with its settings, runs and records, and
      with no word of a chat.
    - What a task or page links is named by its ID and asked by itself.
      A thing that is `out` in decision 3 is in none of these routes, and
      neither is email.
    - They read in a transaction that the database holds to reading,
      apart from decision 12's line.
12. **`staff_reads` has a line for each answer**: the grant, who, what,
    its kind and when. It is committed before the answer is sent, and
    where it cannot be written nothing is.
    - A list is a line too, with what it was of and how many it named.
    - A trigger refuses to change or delete a line, but with its
      organization. `listAccessLog` answers them as a kind of its own
      with the name of who read, for who may read that log.
13. **These tests hold the refusal**, and the page is not offered in a
    release where one is missing:
    - each staff route, with no grant, with one that ended, was ended,
      is another organization's, another team's and another kind's: 404
      and no word of content;
    - each other route that answers content, with a staff account that is
      no member: refused as for a stranger, with a grant and without;
    - a route under `/v1/staff/` that does not call `staffMay`, or is no
      `GET`: the build fails;
    - a line that cannot be written: no answer;
    - each command of `garam`: none prints content.

## The order of the work

| | What | Needs |
|---|---|---|
| 1 | the list of tables with `in` and `out`, and its test | ADR-0467's list |
| 2 | pieces of a file of unknown size | |
| 3 | `orgexport`: rows, worker, the base's parts, Cowork's part | 1, 2 |
| 4 | the five operations, telling, expiry | 3 |
| 5 | email's part | ADR-0476 |
| 6 | `staff_grants`, its operations and `org_changes` | |
| 7 | `staffMay`, the routes, `staff_reads`, the tests of decision 13 | 6 |
| 8 | the list in deployment-needs.md gone through, then the setting | 7 |

Steps 1 to 5 and 6 to 8 do not wait for each other.

## Rejected alternatives

- **A signed address of the object store for the download.** Who has the
  address has the company, and the store would give sealed pieces.
- **A copy of the database's rows.** A company could not read it, and it
  would hold what is left out.
- **One transaction for the whole file.** It would be open for as long
  as the largest organization takes, and hold up the cleaning of rows.
- **A list of what is left out alone.** What nobody thought of would be
  in the file.
- **A permit of the policy service for staff.** A rule somebody writes
  could then open an organization, and one that a grant ended might be
  read late.
- **Staff as a role of an organization.** Every route would have to know
  it. Here every other route goes on not knowing them.
- **A key of the company's own that garam does not have.** The server
  could then not search, send an Inbox row or run a bot for it.
- **A way in for an emergency.** It would be the back door the screen
  says there is not.

## Consequences

- A new table does not pass its test until somebody says whether a
  company takes it along.
- An export costs reads of the whole organization and room in the store
  for 3 days.
- **What the screen says rests on the deployment too.** The server
  refuses its routes. Who opens the root key is held by decision 9's
  list, which is gone through again when the deployment changes.
- Whoever can put another server in place can go round all of it, and
  two people and a record are what stands before that.
- Names of organizations, members and teams, and when something
  happened, are not sealed, and who looks after the database sees them.
  They are no content in the sense of the screen.
- Support cannot look at what was not allowed, and asks for a second
  grant.

## Signs the decision was wrong

- A value of an `out` table is found in a file.
- An export is `failed` for the largest organizations.
- A file is downloaded and an owner had no Inbox row.
- The root key opened something and no server asked for it.
- `staff_reads` has fewer lines than the staff routes gave answers.
- Staff ask for the setting of decision 9 to be off, to get at something.
