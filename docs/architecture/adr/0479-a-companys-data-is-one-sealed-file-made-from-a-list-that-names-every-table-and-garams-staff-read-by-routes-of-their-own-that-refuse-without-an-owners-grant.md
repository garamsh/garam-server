# ADR 0479: A company's data is one sealed file made from a list that names every table, and garam's staff read by routes of their own that refuse without an owner's grant

> Status: accepted, not built; garam-server's part of garam's ADR-0484;
> amends
> [ADR-0379](./0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
> (decision 9: `unseal` is refused where staff access is offered),
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (decision 3: a piece of a file whose size is not known yet) and
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 1: the list of tables says what a company's data has of each);
> [ADR-0480](./0480-an-orders-words-stay-with-its-maker-as-who-placed-it-is-erased-and-every-copy-of-a-sealed-word-is-sealed.md)
> adds to decision 14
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
   | prepare | an owner in a browser, freshly signed in |
   | download | the owner who prepared it, in a browser, freshly signed in |
   | list, cancel, delete | any owner, in any session of theirs |

   - **The first two read the caller by one function, `ownersSession`: a
     browser's session**, and no command line's, desktop's, phone's or
     other device's, though its person signed in a minute ago. A bearer is
     refused whatever it names. So no program on an owner's PC takes the
     data with a session it found there, and no token of a bot, an app or
     an operator is taken. A test calls each with every kind of session
     and credential.
   - Owner is asked by role with the permits left out, as for deleting the
     organization (ADR-0473 decision 3).
   - A sign-in that is too old is refused with the reason
     `sign_in_again`, as for deleting an account. A download taken up
     again asks anew.
   - **Before each piece of 4 MiB it reads the row again**: that it is
     `ready`, that its key is there, that who downloads is an owner who is
     not suspended, and that the session is live. Where one does not hold
     the connection is cut, short of the file's length. So a deletion ends
     a download within one piece. The 10 minutes alone are not asked
     again.
   - The file is answered by the route itself, as an attachment that is
     not to be stored. No address of the object store is given out and
     no link opens it without the session.
   - One is `preparing` at a time for an organization, held by a unique
     index, and 3 are begun in 24 hours. **An organization has one file**:
     one that is `ready` deletes the one before.
   - What all of them hold together has a limit of the deployment's, past
     which preparing answers `org_export_busy`, and a gauge.
3. **The list of tables says of each what becomes of it here**: `in`,
   with the part of the file it is in, or `out`, with the reason. It is
   the list of ADR-0467 decision 1, and a table with neither fails its
   test.
   - Where one table holds both, the line names what tells them apart:

     | In the file | Not in it |
     |---|---|
     | a page of the organization | a person's own copy, and a page of a bot's memory |
     | a page's comments | the messages of a chat room in it |
     | a task | what an errand's bot asked its owner alone |
     | an email | one that is spam, and one that is `held` |

   - What is in the trash is in the file under `trash/`. A task nobody may
     see yet (ADR-0467 decision 17) is in it, and `README.txt` says how
     many.
   - A second test fills one organization with a value of each kind and of
     each line above, makes the file, and looks for each value in it.
     Every `in` value is found, and no `out` value is. A second
     organization's values are in neither.
   - Columns count too: a key, a token, a digest or a hash of a password
     is `out` in a table that is `in`.
   - **The policy service's tables stand in a list of the same kind
     there**, with the same test.
4. **Each package writes its own part.** The base declares
   `Part`, which writes what one package has of an organization to a
   writer. Cowork gives its part by the interface of ADR-0467 decision 3,
   and the policy service the rules and its records by an operation of its
   own. `orgexport` reads no table of another. Where the policy service
   does not answer, the file is not made.
5. **It is a ZIP that a person can open and a program can read:**

   | In it | As |
   |---|---|
   | `README.txt` | what is in it, what is not, and when it was made |
   | `manifest.json` | the format's version, the parts, and each file with its length and SHA-256 |
   | `documents/`, `trash/` | the tree of pages, each in Markdown, with its comments beside it and its files as they were uploaded |
   | `tasks/` | one JSON file for each, with comments, questions and answers |
   | `email/` | one `.eml` for each, made again from what is kept, with its attachments |
   | `organization/` | members, teams, projects, roles, rules, bots and connections by name, in JSON |
   | `records/` | access and changes, one JSON line for each |

   - **Programs will read it, so its form is kept from the first
     release.** It is ZIP64. A change of the form raises the version, and
     a test compares a made file with one that is kept.
   - A page's Markdown is ADR-0299's. A name in the ZIP is made from the
     title and the ID, with no `..`, no separator, no control character,
     no mark that turns the direction and none that Windows refuses. It is
     no name Windows reserves, ends in no dot or space, and is at most 120
     bytes, cut at a whole character. Folders go 8 deep, and what is
     deeper stands at that level.
   - No CSV is written: a spreadsheet would run a cell that begins with
     `=`. In an `.eml` no value brings a line break into a header.
     `README.txt` says that uploaded files are as somebody uploaded them
     and may hold a program.
   - An `.eml` says in a header of garam's that it was made again, since
     the raw email is not kept (ADR-0476).
   - **A record is written in the shape of `listAccessLog`'s line.** How
     somebody signed in, their device and their session are `out` for
     everybody, and the name of a thing that is `out` is left out. Who
     wrote to whom and when (`audit_send_events`) is `out`: it is of the
     chats that are left out.
   - **Only what does not open under a key that did open is named and
     passed.** A key, the store or the policy service that is out of reach
     is waited for, and in the end the file is `failed`. The row counts
     what was passed, and the page shows that number beside the download.
   - **`org_export_passed` has the kind and the ID of each**, the first
     1,000 of them, and no title. An owner lists them, and a title is
     read then, by the right that owner has to that thing. They are
     deleted with the file. `manifest.json` has the same kinds and IDs.
6. **`serve api` makes it, one at a time in a process.** It takes a row
   by a lease of one minute that it renews. It takes the smallest that
   waits, by the organization's storage, and one that waited an hour
   before any. The page says that it waits.
   - It reads in short transactions, a hundred rows each. So the file is
     no picture of one moment, and `README.txt` says from when to when.
   - A process that stopped leaves a lease that ends. The next begins
     anew, and the pieces of the former are deleted. After three it is
     `failed`, and its owner has an Inbox row. A server that is told to
     stop does not count as one of the three.
   - At each batch it looks whether it was canceled, and whether who
     asked is still an owner and not suspended.
   - Nothing is written to a disk or to the store in plaintext.
7. **The file is sealed in pieces of 4 MiB under a key of its own**, by
   ADR-0385's code, and that key under the organization's space key. Each
   try has a new key.
   - Since the size is not known, a piece is bound to the export, the
     try, its number, the object's ID and **whether it is the last**, in
     place of the size and the count. It has a kind of its own, so that no
     piece of a page's file opens as one. A file cut short does not open
     to its end, and is not `ready`.
   - The key stands in `sealedTables`, with the foreign key to
     `cowork_space_keys` a file has, so that a rotation keeps it.
   - It counts towards no storage of the organization's, so a full one
     can leave. Its limit is what an organization's limits of storage
     come to together.
   - Without an object store the operation answers
     `org_export_unconfigured`, and the page is not shown.
8. **It goes after 3 days**, or at once where it is canceled, deleted,
   or who prepared it is no owner any more or is suspended, for whatever
   reason. A trigger on `org_members` does the last.
   - The key is deleted in that transaction, so nothing opens it from
     then on, and a download under way ends with the piece it is at. The
     objects are due at once and not seven days later.
   - An organization that is deleted takes its exports with it.
   - **Everybody is told in the same transaction as the act**: a row in
     `org_changes` and an Inbox row for every owner and administrator, who
     did it among them, at the start and at each download. So the one
     owner of a company learns what somebody did with their session. A
     download's is committed before the first byte. One that cannot be
     written sends nothing.

### Garam's staff

9. **It is offered only where the server's refusal is all there is.**
   `GARAM_STAFF_READERS` names the accounts that are staff, and none
   means that the routes do not exist, the page is not shown and nothing
   says that staff cannot open content. An operator sets it once each of
   these holds in the deployment:
   - only the server's own identity may have the root key open
     something, and no person's;
   - **no person's identity may write to garam's database or to the
     policy service's**, nor act as the role that owns their objects. Who
     writes a session, a membership, a grant or a rule there is let in by
     the server itself, with the root key never touched. A repair by hand
     is a change another person approved, run as a job;
   - the same holds for what garam believes about who somebody is: the
     keys it signs tokens with, the settings of the sign-in providers, and
     the mail service that carries the codes to sign in;
   - who may change one of these, or run a program as the server, does so
     by a change another person approved;
   - every such change, every connection to either database that is not a
     server's own and every use of the root key is in a record that none
     of these people can alter, and somebody looks at it;
   - **every column that decision 14 seals is sealed**, no row is left at
     key version 0, and copies of the database from before have expired.
     The root key is in none;
   - no log and no trace has a word of an organization's content. A test
     of the server holds that for its own, and the databases write no row
     and no parameter into their logs, by a setting that is named in the
     list.

   The server refuses to start with the setting while a row that decision
   14 names is not sealed. **`garam cowork unseal` is refused while it is
   set**, since it writes content in plaintext. deployment-needs.md has
   these as a list to go through, with who did and when. The download of
   decisions 1 to 8 waits for none of it.
10. **`staff_grants` has a row for each time an owner allows it**: the
    organization, who allowed it, the reason, sealed as decision 7's key
    is kept, when it began and when it ends. `staff_grant_scopes` has each
    team or project with `documents` or `bots`, and each task by its ID.
    - The end is in the row from the start, 1, 3 or 7 days later. The
      database refuses a row with none or with a later one.
    - It is made and changed by `ownersSession`, freshly signed in, as
      decision 2 has it. **Any owner ends it, in any session of theirs,
      with no new sign-in.** A change ends the row and makes another. Each
      is a row of `org_changes` and an Inbox row for every owner and
      administrator, who did it among them.
    - It ends too where who allowed it is no active owner any more. An
      organization that is being deleted answers 404 here.
11. **Staff read by routes of their own, and one function decides,
    `staffMay`.** The routes are all `GET`, under `/v1/staff/`. The
    caller is an account of the setting that signed in within 12 hours.
    - It reads the grant's row at each request, by the database's clock.
      There is no cache, so an end is an end at the next request. **A file
      is answered in pieces, and the row is read before each.** No grant,
      one that ended and one for something else are one answer, 404.
    - **It asks no policy service and takes no permit.** Nothing that an
      organization or garam writes as a rule opens it, and being staff
      opens no other route.
    - **A team or project opens the documents that are shared with it, and
      the bots that stand in it**: their settings, runs and records, with
      no word of a chat and no task's title.
    - **A task is opened by its own ID alone, picked by an owner.** A task
      has no team: its people are of several, so a team would open what
      nobody chose. An owner picks one they may read, or gives the link of
      one they may not, and then sees no more of it than that it is there.
    - What a task or page links is named by its ID and asked by itself.
      A thing that is `out` in decision 3 is in none of these routes, and
      neither is email.
    - They read in a transaction that the database holds to reading,
      apart from decision 12's line.
    - Who is taken off the setting is refused once every server runs with
      the new one. A deployment that needs it sooner ends their sessions.
12. **`staff_reads` has a line for each answer**: the grant, who, what,
    its kind and when. It is committed before the answer is sent, and
    where it cannot be written nothing is.
    - A list is a line too, with what it was of and how many it named.
    - It holds the name that member of staff went by then, and erasing
      their account leaves it. They are told so before they are named in
      the setting.
    - A trigger refuses to change or delete a line, but with its
      organization. `listAccessLog` answers them as a kind of its own,
      for who may read that log.
13. **These tests hold the refusal**, and the page is not offered in a
    release where one is missing:
    - each staff route, with no grant, with one that ended, was ended,
      is another organization's, another team's, another kind's and
      another task's: 404 and no word of content;
    - a file being answered while the grant is ended, and a download while
      the file is deleted, its owner is taken down, suspended or signed
      out: cut within a piece;
    - each other route that answers content, with a staff account that is
      no member: refused as for a stranger, with a grant and without;
    - a route under `/v1/staff/` that does not call `staffMay`, or is no
      `GET`: the build fails;
    - a line that cannot be written: no answer;
    - each command of `garam`: none prints content, and none gives a
      session, a membership, a role or a grant, but for a closed list by
      name (`bootstrap-owner`, `account-deletion restore`), which decision
      9's approval covers. An owner given by one is a row of `org_changes`
      that every owner is shown.

### Sealing what is not sealed

14. **The words of an organization that are kept in plaintext today are
    sealed first**, as a task's are (ADR-0467 decision 5):

    | What | Under the key of |
    |---|---|
    | what a bot in a seat and a registered bot are told to be and do (`bot_seat_terms`, `registered_bots`) | the organization |
    | what is declared for a cluster's bot (`bot_declarations`) | the organization |
    | the messages of an order (`store_order_messages`) | who placed it, with whom it stays (ADR-0422) |

    - Each is in `sealedTables`, and the list of tables says of each column
      whether it is content and whether it is sealed. A test fails for
      content that is neither sealed nor named below.
    - **Not sealed, and named on the screen**: names, settings, and the
      permission rules, which the policy service reads. A product's text is
      not sealed either: whoever buys it reads it.
    - **Moving the rows there are changes people's data**, so it is a step
      of its own with a security review of its own. It goes as ADR-0379's
      sealing went, by batches, with a count of what is left, and a server
      that cannot read the sealed form never runs beside one that writes
      it.

## The order of the work

| | What | Needs |
|---|---|---|
| 1 | the list of tables with `in` and `out`, and its test | ADR-0467's list |
| 2 | pieces of a file of unknown size | |
| 3 | `orgexport`: rows, worker, the base's parts, Cowork's part | 1, 2 |
| 4 | the five operations, telling, expiry | 3, ADR-0473's `org_changes` and its asking of the owner's role, the Inbox's rows of ADR-0467 with a kind for this |
| 5 | email's part | ADR-0476 |
| 6 | `staff_grants`, its operations | the same as 4 |
| 7 | `staffMay`, the routes, `staff_reads`, the tests of decision 13 | 6 |
| 8 | **sealing what is not sealed (14), the rows there are among it** | a security review of its own |
| 9 | the list in deployment-needs.md gone through, then the setting | 7, 8 |

Steps 1 to 5 and 6 to 9 do not wait for each other. The kind of an Inbox
row is garam's contract, and an app that does not know it draws the row's
one sentence and no press.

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
- **A team opening its people's tasks.** Somebody in two teams would open
  the other team's.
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
  refuses its routes. Who opens the root key or writes to a database is
  held by decision 9's list, which is gone through again when the
  deployment changes.
- Whoever can put another server in place, **or write to either
  database**, can go round all of it, and two people and a record are what
  stands before that.
- Names, settings, rules, and when something happened, are not sealed, and
  who looks after the database sees them. The screen says so.
- An owner allows a task at a time, which is more work for them than a
  team.
- Support cannot look at what was not allowed, and asks for a second
  grant.

## Signs the decision was wrong

- A value of an `out` table is found in a file.
- An export is `failed` for the largest organizations.
- A file is downloaded and an owner had no Inbox row.
- A program outside garam breaks on a file, its version unchanged.
- The root key opened something and no server asked for it.
- `staff_reads` has fewer lines than the staff routes gave answers.
- Staff ask for the setting of decision 9 to be off, to get at something.
