# ADR 0476: A domain is proved by garam's own value and looked at every hour, raw email comes from one port and is sealed, and a send is judged by the run it is made in

> Status: accepted, not built; garam-server's part of garam's ADR-0482;
> amends
> [ADR-0359](./0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)
> (decision 3: the addresses of a bot's email are kept, sealed),
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (the store's port moves below Cowork and gains a read that streams),
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 1: the tables of this record are the base's) and
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
> (decision 7: deleting an account deletes the registration's rows and
> not its email, and decision 8: a seat's forwarded address goes to its
> next bot); decisions 1, 19, 20 and 22 amended by
> [ADR-0477](./0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
> (who is responsible is a row of `bot_answerers`; see Errata);
> decision 8 amended by
> [ADR-0490](./0490-each-serve-api-takes-four-emails-at-once-of-which-one-organizations-are-two-at-most.md)
> (four emails are taken at once)
> Date: 2026-12-31

garam's ADR-0482 says how an organization connects its domain, what a
bot's email is, who reads it, which sends wait and what an email starts.
This record is how garam-server proves the domain, and receives, keeps,
judges and sends the email. **Email** is with the internet, and **mail**
is what garam's bots and members send each other.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong
- Errata

## Context

Read at `e1941b5632845bdf37123ff669691d702a91b8d9`.

- **garam sends email and receives none.** `mail.Sender` is one port
  with an SMTP adapter, and names no service (ADR-0359 decision 1). Its
  message is one address, a subject and two texts.
- **What comes back is heard at `POST /mail/sns`**, by a signature and a
  list of topics (ADR-0359 decision 8). It keeps a hash of an address.
- **`blob.Store` keeps objects of 8 MiB at most and reads each whole.**
  An email as it came can be larger. The port is inside Cowork's
  package, which the base may not import (ADR-0467 decision 2).
- **A mail service may replace the `Message-ID` it is given** and answer
  with its own. An answer to the email then names an ID that garam did
  not choose.
- **A mail service verifies a domain for its own account**, which is
  the deployment's and not an organization's. Verified once, it would
  serve whichever organization asked. It may take the names under a
  domain as verified with it.
- **ADR-0475 makes a row for each run**, with who asked and the mark.

## Decision

### Whose it is

1. **`platform/internal/agentemail` is a domain of its own**, with its
   store in a package under it, and its document is
   [agent-email.md](../agent-email.md). Its tables are the base's:
   `email_domains`, `email_addresses`, `email_address_holders`,
   `email_settings`, `email_readers`, `email_threads`, `emails`,
   `email_attachments`, `email_sends`,
   `email_returns` and `email_org_states`. The invitation's sending
   stays where it is.

### The domain

2. **`email_domains` has a row for each connecting**, by an
   organization and a name: the random value, whether it receives and
   sends or only sends, its state, what the last look found of each
   record, and when. The states are `pending`, `connected`, `doubted`,
   `stopped` and `ended`. The row keeps the time of each change of state,
   so that who had the name at any moment can be read.
   - A unique index lets one row of a name be `connected`, `doubted` or
     `stopped`. Any number may be `pending`, and none of those keeps
     another back.
   - The value is 128 random bits in a TXT record at a name of garam's
     own under the domain. An ended row's value is accepted by nothing.
   - A name is kept in lower case and in its ASCII form. It has two
     labels at least and is not the domain garam sends its own email
     from. Where it has an MX record that is not the service's, a
     connecting that receives is refused with `email.domain_in_use`.
   - An organization has 5 rows not ended, 3 of them `pending`. The
     deployment has a limit on all that are `pending`, a setting, since
     each takes one of the names the mail service allows.
3. **One port, `Domains`, tells the mail service of a name** and
   answers the records it wants, whether it sees them, and takes the
   name off again. It is asked for a name and for no organization.
   - **What the service says of a domain opens nothing by itself.** A
     domain is `connected` where garam's own look found the value and
     the service sees its records.
   - Two rows of one name are one name at the service. It is taken off
     when the last of them ended, and only where garam put it there.
   - Its credential may make, read and delete names, and nothing else
     at the service.
4. **`serve api` looks at every domain once an hour**, and at a pending
   one every 5 minutes in its first day, under an advisory lock. It
   applies garam's ADR-0482 decision 3 in one function of the row, what
   was found and the time.
   - **An answer without the value and no answer are kept apart.** That
     the name does not exist is an answer without it. Such an answer
     makes the domain `doubted`: its sends wait, and the next look is
     10 minutes later. A second makes it `stopped`. No answer for 24
     hours stops it, and 7 days of it end it as the value gone does.
   - **Where the value is gone and another organization's `pending` row
     has its own there, the first look makes the domain `stopped`** and
     the second, 10 minutes later at the earliest, ends it and connects
     the other, in one transaction under a lock of the name.
   - `stopped` and `ended` are each one transaction with the row of
     `org_changes` and the administrators' Inbox rows.
   - An address's row names its domain's row. A change of the domain's
     state therefore reaches each address with no second write.
   - Names are asked of the resolver the deployment has, which keeps no
     answer longer than 10 minutes, whatever the domain asks. No name
     server that a domain names is dialled.
   - A person's "look now" is one look, once a minute for a domain.

### Where raw email comes from

5. **One port, `Source`, gives garam an email as it came.** It has three
   operations:

   | Operation | What it does |
   |---|---|
   | take | answers one that waits, and hides it from others for a time |
   | open | reads its raw text as a stream, up to 40 MiB |
   | done | deletes the raw text and what announced it |

   What is taken says its ID at the source, the addresses it was really
   delivered to, when the source received it, its size, and what the
   source judged: spam, virus, and DMARC with what the domain asks. An
   answer the source does not have is "not known".
   - **The addresses are the envelope's and never the headers'.** A
     header says what its writer liked.
   - **garam verifies the signatures itself, over the raw text, and
     takes no source's word or header for it** (decision 9). A service
     may say that a signature holds without saying whose.
   - **Nothing outside an adapter names a service.** One contract test
     runs over every adapter, and a second adapter for tests holds
     emails in memory.
   - With no source set a deployment has no email. A bot's cannot be
     turned on there, and the route answers `email_unconfigured`.
6. **The first adapter is for Amazon SES**, which puts the raw email in
   a bucket and announces it on a queue garam reads.
   - The service receives for every name it was told of, by one rule
     that names none. So a new domain needs no change there.
   - The bucket is read and emptied by the S3 adapter there is, over a
     bucket and a credential of its own. The queue is all that is new.
   - The adapter of `Domains` for the same service uses that service's
     API for names, and nothing else in garam does.
   - It takes an announcement only with a signature that verifies, by
     ADR-0359 decision 8's code, of the one topic that is set, and for
     an object under the prefix that is set.
   - garam opens no address to the internet for it and dials out alone.
   - The bucket encrypts what it keeps and keeps no former version, so
     that "done" leaves nothing. The queue keeps the announcement's own
     signature, with no raw delivery.
7. **The object store's port goes to `platform/internal/blob`**, below
   Cowork and email, and so does the sealing of a file in pieces. It
   gains one operation, a read that streams with a limit the caller
   gives. What garam itself stores there keeps the limit of 8 MiB.

### Taking one in

8. **Each `serve api` takes one email at a time**, so what a large one
   costs in memory is bounded, and takes from the organizations in turn.
   In order:
   - it finds, for each address it was delivered to, who had it **when
     the source received the email, and never when garam takes it**: the
     holder of the address then, whose domain row was `connected`,
     `doubted` or `stopped` and whose email was on. One that came while
     it was not `connected` is `held`: no list, thread or Inbox has it
     until the domain goes on, and it is deleted where the connection
     ends. Where nobody had the address then, the raw text is deleted,
     whoever has it now, and a count goes up. No answer is sent, since
     the sender's address may be another's;
   - it reads the parts, within 100 parts, 10 levels, 1 MiB of text and
     256 KiB of headers. One past any of these is kept as far as it was
     read, and says so;
   - it seals and stores the attachments, then writes the email, its
     thread and both Inbox rows in one transaction, and only then says
     done.

   One delivered to two bots is two emails, each of its own.
   - **What is taken twice is kept once**: the ID at the source and the
     address are unique together.
   - One that fails is tried again as the source hides it no more. After
     five times it is set aside and counted, and the responsible person
     has a row that says an email came that could not be read.
     `garam email retry` takes it again.
   - **What comes has limits**, 200 an hour for an address and 1,000 for
     an organization, as settings. Past one the email waits at the source
     and is taken later.
   - **Email takes 20% of an organization's storage at most**, a setting
     too. Past that, or with the storage full, the text is kept and the
     attachments are not, and the email says so.
   - Where the key of an organization is out of reach its email alone
     waits at the source. Nothing is kept in plaintext.
9. **The judgement is kept with the email and decides once**, by garam's
   ADR-0482 decision 11: a virus keeps the head alone. Spam sets `spam`,
   and so does a failed DMARC of an email that came straight, where the
   domain asks for `quarantine` or `reject`. With `none`, or "not known",
   it does not.
   - `sender_known` is set here and nowhere else. The email has one From
     field with one address, and it is no address of this bot. A DKIM
     signature holds whose `d=` is that address's domain or the
     organizational domain above it, by the public suffix list. It covers
     From and the whole body, with no `l=`, and has not expired. By a
     forwarding address the From is on another domain than the address
     that is forwarded.
   - A key that cannot be read now is tried again before the email is
     judged, for an hour at most. Then the sender is not known.
   - **`References`, `In-Reply-To`, `To`, `Cc` and `Reply-To` are kept
     with whether that signature covers them**, and one it does not
     cover is not used to join a thread or to say who took part.
   - An email whose `Message-ID` and sender that bot has already is kept
     and starts nothing.
   - An email that says it is automatic, of a list or a return notice is
     marked so, and nothing answers it.
   - **By a forwarding address, a `List-Id` or `List-Post` that names
     the forwarded address is not counted, nor is a `Precedence` beside
     it**: that address is a group, and marks each email it passes on.
     A list header that names anything else is counted, and so is
     `Auto-Submitted`. Which headers a real group writes is read from
     emails of one before step 6 is built, and those are its test's.

### Threads

10. **Each email garam sends carries an ID garam drew**, random, in
    `References`, beside those it answers. A mail program copies that
    into an answer. The ID the service answered is kept too.
    - An email that comes joins the thread of the first ID it names that
      is kept for that bot, by the part before the `@`, and only where
      its sender is known and wrote or was sent an email of that thread.
    - What a run may read of a thread is what its sender wrote or was
      sent.

### Sealing

11. **What an email says and to whom is sealed under the organization's
    space key**, each row under a key of its own bound to its place, as a
    task's is (ADR-0467 decision 5): the addresses, names, subject, text,
    and the attachments' names and types. The attachments' content is
    sealed in pieces, as a file of Cowork's is.
    - In plaintext are the bot, the thread, the direction, when, the
      size, how many attachments, the judgement, and the state of a send.
    - **To find a thread or an address without opening rows** there are
      digests, keyed by a value of the organization's that is drawn once
      and sealed under its space key. So a reader of the database can
      compare no address with them.
    - The columns are in `sealedTables`, and there is no plaintext form.
    - This is what changes in ADR-0359 decision 3. It stands for the
      addresses garam itself writes to.

### Addresses

12. **`email_addresses` has a row for each address an organization
    gave**: the organization, the name, the domain's row, and its kind,
    `own`, `forwarded` or `forwarding`. **`email_address_holders` says
    which bot had it, from when and until when.**
    - The organization and the address are unique together, and the row
      stays when the bot goes. An `own` one has one holder for good.
    - **A `forwarded` one is the organization's.** It is given to another
      bot by `iam:email-domain.manage` with a session: in one transaction
      the holder ends and the next begins, and the `forwarding` one goes
      with it. A seat's goes to the seat's next bot as that one is
      accepted. What came to the former stays its own.
    - Email is found by the holder's row and never by the address's text,
      so who has an address of that name later finds nothing of before.
      Another organization that has the domain later has rows of its own.
    - The same organization connecting a name again gives its rows the
      new domain row.
    - An organization that is deleted ends its domains too.
13. **A `forwarded` address has a `forwarding` one of its own**, whose
    name ends in 80 random bits. It is `unconfirmed` until an email of
    garam's with its value came to the forwarding address.
    - **Until then nothing that comes there is kept as an email or read
      by anybody.** The one exception is a mail service's question
      whether it may forward. It is known by a signature of that
      service's domain, and garam keeps its link and number alone,
      sealed, and the link only where its host is that service's. They
      are read by a session with `iam:email-domain.manage`, and deleted
      when the address is confirmed or after 7 days.
    - **Such a question that comes later goes the same way** and never to
      the bot. The services garam knows are a list in the code, each with
      its test. The first has Google's.
    - The email that confirms goes by `mail.Sender`, to 5 addresses an
      organization a day and never to one on garam's list of returns.
    - It works only where a row of its own domain, for sending, is
      `connected` too.

### Sending

14. **One function judges each send, from the run and never from what
    the bot says of itself.** It answers go, wait or refuse, in this
    order:
    - the parties of the run are asked for `iam:email.send` on the bot
      (ADR-0475 decision 6);
    - the address it goes from is a row this bot holds, confirmed, on a
      domain of this organization's that is `connected`. On one that is
      `doubted` the send is `delayed` until the next look;
    - the organization is not stopped, no address it goes to is one that
      came back or forwards to the bot, and the limits allow it;
    - the bot's value is "always ask": wait;
    - the run began in outside words, or is on a task that bears the
      mark, and one of the three of garam's ADR-0482 decision 15
      holds: wait;
    - the run was given an email's words, and the send goes to an address
      that is neither the known sender of the email it answers nor in a
      message a person wrote in that conversation: wait;
    - else go.

    **How a run began is read from its kind and never from the mark**,
    since one that a person began bears the mark too once it read an
    email. A request that names no run is judged as
    one that began outside. The email a run answers and its sender are
    read from the rows the run was started for or was given.
    - "A message a person wrote" is a row of the chat with a person as
      its writer. A page, a card's words and the bot's own answer are
      none. The address is compared in its normal form.
15. **`email_sends` holds a send from the moment it is asked.** Its
    states are `waiting`, `delayed`, `sending`, `sent`, `returned`,
    `refused`, `lapsed`, `failed` and `unclear`.
    - What waits is pressed with a session of the responsible person,
      with the revision they were shown. The function runs again but for
      its two answers of wait. A bot's token is refused at that route.
    - It has the whole email from then on, its attachments as copies, so
      a page changed later changes nothing of what waits.
    - `sending` is committed before the service is dialled. **An email is
      handed over once at the most**: where the connection was lost
      after the text was sent it is `unclear`, and garam does not send it
      again. The responsible person has a row that says so, and sends it
      again, as a send of its own, or ends it.
    - `waiting` for 7 days is `lapsed`.
16. **`Outbox` is the port it goes out by**, beside `mail.Sender` and
    over the same SMTP code: several addresses, a text, attachments,
    `In-Reply-To`, `References` and `Auto-Submitted`. It answers the ID
    the service gave.
    - Its host and credential are settings of their own, so what bots
      send is kept apart from garam's invitations.
    - A list of fixed headers is a setting, for a service that sorts
      email by one. garam knows none by name.
    - **Each organization is a division of its own at the service**,
      where the service has such a thing, so that its standing is its
      own. `Domains` makes one with the organization's first domain, and
      `Outbox` names it with each send.
    - Each send carries its own random ID as the service's tag, so what
      comes back finds it whether or not the service's ID was kept.
    - **`Outbox` takes the row of an address and no text for it.** A
      signing record lets garam sign for each address of a domain, so
      this is where that is held. It writes From and the envelope's
      sender from the row, reads both back from the finished email and
      refuses one that differs. A test sends with an address that is not
      there, another bot's, another organization's and one on a stopped
      domain.
    - `mail.Sender` refuses a From on a domain that is in
      `email_domains`, and its credential is limited to garam's own.
    - The sender's name is the bot's and the organization's, with no
      character a header gives a meaning.

### Limits and stopping

17. **Addresses are counted, not emails**: one to three people counts
    three. The rows of the last 24 hours are counted in the transaction
    that makes the send, under a lock of the organization and one of the
    deployment.

    | Setting | Without it |
    |---|---|
    | a bot's limit | 50 |
    | an organization's | 200 |
    | the deployment's | none is assumed: email does not start without it |

    The last is what the mail service allows the deployment. What waits
    counts when it is pressed.
18. **What comes back is heard by the route there is**, `POST
    /mail/sns`, for a topic set for email alone, and is matched to its
    send by the tag of decision 16 or the ID the service answered.
    - One whose send is still `sending` is answered so that the service
      tells it again. One that matches none is dropped and counted. A
      return for one that is `unclear` settles it.
    - An address that does not exist, or whose holder reported the
      email, goes to `email_returns` for that organization, as a keyed
      digest. It gets no more from that organization. garam's own
      invitations have their own list.
    - A return can be taken off by a person with
      `iam:email-domain.manage`, and a report by nobody. The service's
      own list that holds for the whole account is off, since one
      organization's return would close an address to all.
    - **Each report is told**: a row to the organization's
      administrators, and a count that who runs the deployment is alarmed
      by.
    - **An organization is stopped at 5 returns among the last 100
      addresses it wrote to, or 2 reports among the last 1,000**, in the
      transaction that records the last of them. The numbers are
      settings. Its administrators have a row of kind `event`.
    - `garam email stop`, `resume` and `status` are for who runs the
      deployment, by the organization. Each act is in `org_changes`.
    - What has been handed to the service is not called back.
    - An organization that is stopped keeps its domains, and none of its
      sends passes decision 14's function.

### What an email starts

19. **A run may be of the kind `email`**, one more of ADR-0475's
    `bot_runs`. It bears the mark as it is made, and names the Inbox
    rows of one thread.
    - Its conversation is the thread. `startable` gives the rows that
      were never started, where an automation of the bot's on new email
      is on. One that was cut short is started again by a person alone.
    - For a cluster's bot the automation is a row of `bot_automations`
      with no schedule. For a registered bot the desktop asks by
      `beginBotRun`.
    - **It is written with a session of the responsible person alone**,
      and a unique index lets one of a bot be on. The transaction that
      names another as responsible turns it off.
    - **Its token opens a closed list of routes, by name**: its thread
      and the text of its attachments, an answer, a task given, and the
      picked pages. Every other route answers `bot.run_restricted`, and
      a route added later is refused until it is named.
    - The automation names one address of the bot, and only that one's
      email starts it. With no page picked the route of an answer is
      closed as well.
    - `bot_automation_pages` has the pages that person picked, and when.
      For a registered bot the desktop names them, with its owner's
      session, as the run begins. The answer that opens a page to somebody
      who may change it says that it is among them.
    - Each read of a page asks who picked it and the bot, and answers the
      page alone.
    - The counts are ADR-0475 decision 10's, by the keyed digest of the
      sender's address.

### Who may, and the record

20. **`email.send` and `email.read` join the schema**, for a person and
    a bot, on an organization and a bot. The owner's, the
    administrator's, the member's and the worker's role hold both.
    `email-domain.manage` is a person's on an organization, held by the
    owner's and the administrator's, and its routes take a session.
    Turning email on, its value, its responsible person and its readers
    ask `iam:bot.configure` and take a session.
    - **Who reads is a row and not a role.** `email_settings` has the one
      responsible, and `email_readers` the people and teams beside them.
      One function answers whether a person may read a bot's email, by
      those rows and then by the policy. The table is there from the
      first migration.
    - **A bot's request asks it of everybody who asked in its run**
      (ADR-0475 decision 6), in a chat too. Where one may not, the email
      is answered as not there. A run of the kind `email` is the one
      exception, for its own thread. In work that started by itself no
      list, search or name gives an email.
    - Pressing, deleting a thread and the automation are the responsible
      person's alone.
    - These changes, each press and each stop are rows of `org_changes`,
      with no address of an outsider and no subject.
21. **No log, trace, metric or error holds an address, a subject, a
    header or a word of an email.** The metrics are how many wait at the
    source and how old the oldest is, how many were set aside, and sends
    by state.

### Erasing

22. **A thread the responsible person deletes goes at once with its
    objects' names on the list of those to delete.** The spam folder is
    emptied at 30 days.
    - **Email hangs on the organization and on no registration, member or
      account.** Where one of those ends, the bot's `email_settings` is
      left with nobody responsible, its readers are taken off and its
      automation is off, in that transaction. No route answers a word of
      it. The administrators have a row.
    - A person with `iam:email-domain.manage` then names who is
      responsible, or deletes it. Nothing deletes it by its age.
    - The operation that deletes a bot says in its request whether its
      email goes too, and without a word it stays.
    - A person's account that is erased is taken off as responsible and
      as a reader everywhere.
    - The source keeps what garam never took for 14 days at most. The
      deployment sets that at the source.

## The order of the work

| | What | After |
|---|---|---|
| 1 | the store's port and the sealing in pieces move (7) | nothing |
| 2 | domains: the rows, `Domains`, the look, the ending (2 to 4) | garam's contract |
| 3 | addresses and their holders, settings, readers, tables, sealing, the actions, erasing (1, 11, 12, 20, 22) | garam's contract |
| 4 | `Source`, the SES adapter, taking in, threads (5, 6, 8 to 10) | 1 to 3 |
| 5 | sending, what waits, limits, what comes back (14 to 18) | 2, 3 |
| 6 | forwarded addresses (13) | 4, 5 |
| 7 | the run of an email (19) | 4, 5, ADR-0475's steps 2 to 6 |

4 and 5 are built side by side. A security review reads 2, 4 and 5
together before a deployment turns email on, and 6 and 7 each by itself.

## Rejected alternatives

- **A client of one mail service through all of the code.** The service
  could be changed by no setting. `Domains`, `Source` and `Outbox` hold
  what differs.
- **An SMTP server of garam's own.** It would be open to the internet,
  show where it runs, and garam would judge spam.
- **Taking an email by a request from the service.** While garam is down
  longer than the service tries again, email is lost.
- **Reading the bucket's list and no queue.** The raw text does not say
  to whom it was delivered, and its headers are the writer's.
- **Keeping the raw email.** It holds each address and header twice, and
  what garam shows is not in it.
- **Rows of Cowork's files for attachments.** The base may not name
  them, and a file is a page's.
- **The service's verification as the proof of a domain.** It is the
  deployment's and not an organization's.
- **One row for a name, that changes hands.** What hung on it would have
  to be moved or cut off each time. A row for each connecting leaves the
  old with its own.
- **The mail service's verdict on a signature.** It says that one holds
  and not whose, and its header in the raw text can be written by the
  sender beforehand.
- **Filing an email by who has the address as it is taken.** One that
  waited would go to the next organization that has the name.
- **A signature of garam's own on each email.** The service rewrites
  headers after it, and the key of each domain would be garam's to keep.
- **Judging each send by its text address.** Two spellings of one
  address, or a name inside a header, would pass a comparison.
- **Answering a sender that the address is not there.** Spam would have
  garam write to people who sent nothing.
- **Sending an unclear one again by itself.** A customer would read it
  twice, and a person can look first.
- **A plain hash of an outsider's address.** Whoever read the table
  could test addresses against it.

## Consequences

- garam holds what people outside write, and their addresses. The terms
  and the privacy notice of a deployment say so before it is on.
- The source keeps an email encrypted until garam has taken it.
- garam verifies signatures itself, so it reads the keys of senders'
  domains from the resolver.
- Email nobody is responsible for stays until an administrator decides.
- Another mail service is one adapter for each port and its settings.
  Each organization then has new records to put in its DNS.
- The service has a limit on names, which bounds how many organizations
  a deployment serves.
- A person who mistypes an address hears nothing.
- An organization that writes to a list of wrong addresses stops itself
  at the fifth.
- `serve api` dials the queue, the bucket, the mail service and a
  resolver. One that is down holds email back and no other route.
- A backup of the database holds email that was deleted since, as it
  does every other sealed row.

## Signs the decision was wrong

- An address, a subject or a word of an email is found in a log.
- Emails wait at the source while garam runs.
- Answers begin new threads in ordinary use.
- An organization is stopped that did nothing wrong, or one that did is
  noticed first by the mail service.
- A second adapter needs a change outside its package.
- An email goes out from an address no row has.
- A domain is `connected` whose value is not in its DNS.
- One bot's email is found in another's thread.

## Errata

- 2026-12-31 — decisions 1, 19, 20 and 22 name `email_settings` as the
  place of the one person who is responsible. A bot's connectors have the
  same person, and a bot without email has connectors, so it is ADR-0477's
  table `bot_answerers`
  ([ADR-0477](./0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decision 5). `email_settings` holds whether email is on and its value.
  What those decisions say happens as that person changes or leaves is
  unchanged.
- 2027-01-01 — decision 8 says an email that came while its domain was
  not `connected` is `held`. garam's ADR-0482 decision 3 holds it only
  once the domain is `stopped`, and a domain that is `doubted` receives
  as usual.
- 2027-01-02 — decision 15 says that the function runs again at a press
  but for its two answers of wait. That was wrong of who asked in the
  run: what is kept is their names, not the run, and the press asks the
  policy of the bot and its owner only. The responsible person reads the
  whole email and decides it, and the card is to say who asked (garam's
  ADR-0482, Errata).
