# A bot's email

How garam-server connects an organization's email domain, and receives,
keeps, judges and sends the email of its bots. **Email** is with the
internet. What bots, teams and members send each other in garam is mail
([messaging.md](./messaging.md)), and the invitations and codes garam
itself sends are ADR-0359's.

This document follows
[ADR-0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md),
garam-server's part of garam's ADR-0482, which says what a person sees
and decides.

**Built:** the rows of a connecting, the port `Domains` with its adapters
in memory and over Amazon SES, what a look finds in the DNS, the one function that judges it,
and what connects, looks at, disconnects and releases a domain. The rows
of an own address, who had it, the settings, the readers and
`bot_answerers`, sealed, with what gives a bot its address, sets who it is
for and answers by those rows who may read; a member who leaves or is
suspended, a deleted team and an ended registration are taken off by the
database. All of it is in `platform/internal/agentemail`. The routes of a
domain, of a bot's email and of who is responsible for email left behind
are served, with `iam:email-domain.manage` asked of a person's session,
and what is set of a bot's email or of who answers for it is a line of the
access log, written in the change's transaction, with no address.
Where a deployment sets the mail service, `serve api` connects domains and
one of its processes at a time looks at those due; where none is set it
connects none, and answers `email_unconfigured` to what needs one and to
the list of domains, so that an empty list says none was connected. A
person who asks for a bot's email is answered the same there, since
`available` says only that no domain is connected. An
organization's, a person's and the deployment's connectings are limited
by the hour, the mail service and the DNS are asked with no database
connection held, and domains are listed a page at a time.

**Also built: what comes.** The port `Source` with its adapters in memory
and for Amazon SES, the parser, garam's own check of DKIM, and the taking
of an email into its thread, sealed, with an Inbox row of the bot and of
its responsible person, its attachments counted in the organization's
storage. `serve api` takes where `GARAM_EMAIL_IN_*` says where from, and
`garam email retry` takes again what was set aside.
**Built, and run by nothing yet:** what looks at domains, since `serve
api` does not sweep and a deployment has no adapter of a mail service's
domains; it connects no domain, and answers `email_unconfigured` to what
needs one. So no email is taken for a domain yet.
**Built: what goes.** A bot asks for a send with its credential or a
run's token, the one function judges it, and one that waits is pressed by
the responsible person. It goes by the port `Outbox`, whose adapter is
SMTP, with copies of the pages and files the bot may read, and `serve
api` sweeps what is due. What bounces or is reported is taken from the
service's events, takes the address off, tells the administrators and
stops an organization that reaches a threshold; `garam email
status|stop|resume` is an operator's hand on that. A company's data file
holds the domains, addresses, settings, readers and kept emails, and no
email garam itself sends has a From on a domain that is a company's. No
run is given an email yet, so a send that answers one is answered as not
found.

**Built: what is read.** A bot's threads, one thread, what it sent and
what went with that are answered to a person who reads its email, and to
the bot's token with `iam:email.read` in a run where everybody who asked
in it reads it, both by the rows and then by the policy. To anybody else
there is neither thread nor send, and no bot's token answers a send. The
bot itself is asked too. Where garam's rows say the policy is told of no
such bot, as of a cluster's bot that was deleted, the same question is
asked of the organization, so its email is read still. What is held and
what has not gone is not answered among a thread's emails, and what is
answered bears the mark of outside words, what was sent among it, so a
run that goes by itself is given none of it. A thread is listed by the
oldest and the newest of one folder, spam being a folder of its own, and
by what is still to go only where nothing else is there; a thread's read
has its spam too, each marked. A send a person ended is shown as one
that may have gone, and is dated by when it was first counted as handed
over. A page of a thread is bounded in size as in number, and the next
one begins after the last email gone through, one that went as it was
read among them. Nothing that came attached is said to be kept until it
can be read.

**Decided, not built:** giving a run an email; asking an administrator
for a domain; the Inbox rows and `org_changes` rows of an address's end;
downloading what came attached to an email; leaving a bot's list without
the rows its askers may not read; deleting a bot's email, with the bot
or without it, so a deletion that asks for it is refused; forwarded
addresses; how many emails wait at the source and how old the oldest is,
which the queue's own measures say; telling the responsible person that
a reader was added or that another now answers.

## Current decisions

### The domain

- An organization connects an exact name, such as `agents.company.com`.
  garam has no domain to lend. A TXT record with a random value of
  garam's proves it. The mail service's records are needed too and prove
  nothing.
- Each connecting is a row of `email_domains`. One organization has a
  name at a time, a pending one keeps nobody back, and an organization has
  no second row of a name it has not ended. A row stays when its
  organization is deleted, ended by the database, and an organization
  made again under the name does not read it.
- `serve api` looks every hour. The value or the signing record gone once
  makes sends wait, and gone in two looks stops them and holds what
  comes, unseen. Seven days end the connection. Another organization's
  value in its place stops it at one look and hands the name over at the
  second. The next begins with rows of its own.
- A stop and an end that garam decides write a line of the access log
  and an Inbox row of each administrator, in the change's transaction.
  The Inbox serves the row as one of the organization's data
  (`InboxSubject.company`): to its owners and administrators alone, and
  in no list of tasks.
- **A connecting holds its place while the service and the DNS are
  asked.** A row of `email_connects` is written first and counts against
  the limits; a second connecting of the name by the organization is
  answered at once. A lock that is not had in 2 seconds is answered as
  unavailable. One that failed because the service or the DNS did not
  answer is not counted in the hour.
- A person has a limit of pending names over their organizations, and of
  connectings in an hour; the deployment has both too. How many pending
  places are taken is a metric, beside how many there are.
- **garam takes off only a name it put at the service**, which the
  service's tag says. A name that no row holds and that a request left
  there is taken off by the sweep.
- A look takes 10 seconds at most for one domain, several run at once,
  and names an organization has come before pending ones.
- **A name the service gave up on is made again** where a row of it has
  had its TXT value seen, once a day at most. The domain waits as one
  whose signing record is gone, and shows the new records to write.
- `iam:email-domain.manage` is asked, with a session.

### Addresses

- An address is a row of `email_addresses`: an own one on the connected
  domain, or one in use already whose email is forwarded to a random
  address of garam's and that a returned email confirmed.
  `email_address_holders` says which bot had it and when.
- An own address goes to no second bot. A forwarded one is the
  organization's and can be given to another.
- **A signing record would let garam sign for a whole domain.** The port
  that sends takes the row of an address and no text, and checks the
  finished email against it.

### Receiving

- `Source` gives an email as it came, with the addresses it was
  delivered to, when, and what the service judged. The first adapter
  reads a queue and a bucket of Amazon SES. Nothing else names a service.
- **It is filed by who had the address when it arrived.** Whether that
  address's email was on is read as garam takes it. Each `serve api`
  takes four at once, of which one organization's are half at the most
  ([ADR-0490](./adr/0490-each-serve-api-takes-four-emails-at-once-of-which-one-organizations-are-two-at-most.md)).
  Each is read within bounds, sealed and stored in one transaction with
  its Inbox rows, and then deleted at the source.
- One that is not finished is hidden at the source for five minutes,
  twice as long each time after and six hours at the most; one past a
  bound of the hour for an hour; and one set aside for six hours, so that
  a retry is taken within that. An announcement that does not fit what is
  set stays in the queue and is counted.
- One that comes while the domain is `stopped` is held: it is in no
  thread and no Inbox. A domain in doubt receives as usual.
- **The sender is known only by a signature garam verified itself**, of
  the From's domain or the organizational domain above it, over From and
  the whole text. Neither the servers a domain names nor the mail
  service's word count.
- An email joins a thread by an ID garam or the service gave, and by a
  known sender who took part in it.
- What comes has a limit by the hour for an address and an organization,
  counted by when garam worked on it, whether it was kept or not. Its
  attachments and texts take a share of the organization's storage; past
  it no attachment is kept and a text is cut to 64 KiB.
- Spam keeps no attachment and has no Inbox row. Where the service's
  virus check did not answer, that is kept apart, and what such an email
  holds beside its text goes to no bot.
- Spam is deleted 30 days after it came, with its attachments.
- `serve api` does what is due of the held email every minute, whether
  or not it still receives. Once its domain is connected or in doubt
  again, each is put in its thread and Inboxes as if it came then, the
  first received first and organizations in turn, and spam without an
  Inbox row. Where the connection ended, or the name was connected anew
  since it came, it is deleted with its attachments. It
  came while email was on, so a bot whose email was turned off since
  gets it too, and its responsible person is told. An organization not
  had in five seconds, or whose keys are not reached, waits for the next
  pass.

### Keeping

- Addresses, names, subjects, texts and attachments are sealed under the
  organization's space key. Threads and addresses are found by keyed
  digests.
- **One person is responsible for a bot's email, and people and teams can
  be added who read it.** That person is the owner of an active
  registration, with nobody else named in their place. Where the owner is
  suspended the email is listed as one nobody answers for, and an
  administrator ends the suspension, or ends the registration and then
  names who is responsible. That person is the one who answers for the bot's
  connectors too, in `bot_answerers`
  ([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  decision 5), and the others are in `email_readers`. One function asks
  those rows and then the policy, for a person and for everybody who asked
  in a bot's run.
- Email is the organization's. It stays, read by nobody, where a
  registration, a member or an account ends, until an administrator names
  who is responsible or deletes it. No log holds an address or a word.
- Spam and what a send that reached nobody said have a term of 30 days,
  from when it came or ended. The send stays as a record. What was sent,
  came back, has no known outcome or was ended without one is not deleted
  for its age
  ([ADR-0493](./adr/0493-what-a-send-that-did-not-go-said-is-deleted-thirty-days-after-it-ended.md)).

### Sending

- One function judges a send from the run it is made in: go, wait for
  the responsible person, or refuse. In a run that was given an email's
  words, one to an address nobody in the conversation wrote waits. What
  waits is pressed as it was shown. An email is handed to the service
  once at the most.
- A send from a domain that was not looked at in the last 3 hours is
  delayed, as one from a doubted domain is, and goes after the next
  look.
- Addresses are counted in the last 24 hours for a bot, an organization
  and the deployment. An organization is a division of its own at the
  mail service. One whose email comes back or is reported too often is
  stopped alone, and `garam email resume` lifts it.

### What an email starts

- A run of the kind `email` for one thread, where the responsible
  person's automation on new email is on, one for a bot. Its token opens
  a closed list of routes: the thread, an answer, a task given and the
  pages that person picked.

## Rationale

- Why the mail service's verification is not the proof, why a send is
  judged by a row and not by an address in words, and why the bucket
  alone would not do: ADR-0476 §Rejected alternatives.
- The From of garam's own email is refused on a domain a company has
  proved, not on one only asked for: anyone can ask for a name, and
  asking for garam's own would stop every invitation.

## Open questions

- Whether a list of forwarding servers is trusted for what they say of a
  sender (ARC).
- An organization that has no domain.
