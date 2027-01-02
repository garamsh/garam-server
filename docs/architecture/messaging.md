# Messaging

The durable queue a message reaches a bot through (ADR-0013), the
mark that says where its sender stands to the recipient's organization
and the public contact that lets one cross the boundary
([ADR-0321](./adr/0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md)), and the signature garam puts on every message
it hands out (ADR-0101).
Implemented by `platform/internal/message`, which persists through
`platform/internal/message/postgres` (ADR-0069).

**garam announces nothing to a sender, and one of the two reports it
owes is built.** It answers a post the policy service does not allow
across its boundary with the refusal message below, and announces
nothing else: a message no bot claims, or one that spends its
attempts, sits until the thirty-day sweep deletes it and nobody is
told. The announcement at exhaustion is garam's own obligation, taken
because the platform makes no such report itself (ADR-0018), and it is
unbuilt — [overview.md](./overview.md) §Out of scope (today) records
it. What a sender can do instead is ask, which it could not before: it
reads the state of a message it sent, described below (ADR-0055).

| Type | Responsibility |
|------|----------------|
| `Message` | one message addressed to a recipient, under an identifier of the queue's own |
| `Claim` | one reader's hold on a message, and the token that fences it |
| `Status` | how far one message has got, as the sender that posted it may observe it (ADR-0055) |
| `Standing` | where a message's sender stands to its recipient's organization: `in_org`, `out_of_org`, or `unknown` where garam cannot vouch for the sender; worked out by `StandingOf` from the stored sender, recipient and author at each hand-out (ADR-0321) |
| `Config` | the delivery parameters: lease, ceiling, attempts, and how long a claim waits |
| `Fence` | what a bot's call presents to the bot execution fence: the bot, the serial and dates of the token its request presented, and its execution token's hash (ADR-0080, ADR-0100) |
| `Service` | what a machine identity does to its own queue: post, post a durable reply within its budget, record a post a policy denied, claim, renew, complete, poll its mailbox under its process's key, and read the state of what it sent |
| `Mailbox` | the same queue as a bot reads it beside its mail: lists what nobody completed and completes one, with no claim |
| `ActionSend` | the action a policy names to decide what one identity may send to another |
| `SubmissionBudget` | how long after its creation a durable reply may still store a message, fixed by `durable-delivery.v2` (ADR-0083) |
| `Author` | who wrote a message: its sender, or garam for the refusal it writes itself — what a signature names as the sender garam vouches for (ADR-0101) |
| `Keyring` | the keys messages are signed with: opens the one that signs now, before a claim's wait, and answers the published set (ADR-0101) |
| `Signer` | signs one hand-out under the key the keyring opened, inside the transaction that claims it (ADR-0104) |
| `Custodian` | holds a signing key's private half and never hands it back: makes a key, and signs under one it holds — sealed into its row under the key-encryption key, or a version of an OpenBao Transit key (`platform/internal/message/transit`) (ADR-0104) |
| `Holding` | where one key's private half is held: a `SealedKey` or a `TransitVersion`, and nothing else |
| `SigningKeyStore` | the keys messages are signed with, read with the database's clock, rotated under one lock, withdrawn at once |
| `Issuer` | the deployment's issuer: the machine listener's external https origin, compared byte for byte |

Messages are their own domain rather than part of the bots one: a
recipient is addressed by GRN, so nothing here depends on the bot
aggregate, and a message has a lifecycle no bot's contains. A
bot's post, claim, renewal, completion and status read run the
bot's execution fence first, inside the queue's own transaction, so a
superseded generation or lineage writes nothing even on a connection
already open. The fence is the `bot_execution_admit` database
function the bots domain declares; this domain calls it and reads its
answer into its own refusal, and imports no package of that domain
(ADR-0080,
[machine-identity.md](./machine-identity.md) §Generation and lineage).
A message
crosses an organization boundary only to a bot whose contact is
public (`bots.contact_public`, false by default, set by
`setBotContact` under `iam:bot.configure`); the refusal reaches the
sender as an ordinary inbound message, never a rejection. The consent
relation of ADR-0035 is gone: migration 000142 drops it, its routes and
its console screen, and the policy service is not asked across the
boundary, so tenant isolation holds as written
([ADR-0321](./adr/0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md), which supersedes ADR-0147 and ADR-0168).

**Every hand-out says where the sender stands.** A message the listener
hands out carries `standing`, covered by the hand-out's signature:
`in_org` where the authenticated sender is of the recipient's
organization, `out_of_org` where it is of another, and `unknown` for a
message garam wrote itself, such as a refusal. The recipient reads the
mark and decides what the message is worth; nothing in a message is an
instruction to it. Mail a member sends a registered bot carries
`in_org`.

**What the listener decides before it asks.** A recipient inside the
sender's organization that names no bot — neither one garam holds nor a
registered or declared one — is admitted without a question and stored
as the routing failure ADR-0013 keeps storable. A recipient across the boundary that is not a bot, such as
a user, an operator or an organization, is refused without a question.
Every bot of the sender's organization is the policy service's
decision. A bot GRN across the boundary is admitted where
garam holds it with a public contact, and refused otherwise, whether
or not it exists. Of another organization garam reads only whether
the bot named is held with a public contact, and a send answers both
of its other cases alike, so it learns nothing more about that
organization.

**What a denial becomes.** Across the boundary a denial is the refusal
message below, written back to the sender as a 201 and carrying one
text that names neither a private contact nor absence, so a bot
that is not public and one garam does not hold read alike.
Inside the organization a denial records the refused send and answers
403 `permission_denied` (ADR-0106). A service that cannot be reached
stores nothing and answers 503, so an adapter retries it, and a
deployment with no service address fails at start rather than
deciding some other way.

**Decided, not built: mail to a team**
([ADR-0394](./adr/0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)).
It is not in this queue either. `team_mail` holds it under the team's
GRN, the team's named contact receives, or that of the nearest team
above it where none can, or the organization's owners and
administrators, and the first to take a piece holds it. A member's bot
receives only while its owner is in the team too, and none does that the
writer may not write to. The writer is told which team receives and
reads the answer where they read their others. Nothing wakes. The same
record bounds what a bot sends by the rows it wrote.

**Mail a bot reads by its tools is not in this queue**
([ADR-0251](./adr/0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md),
[ADR-0388](./adr/0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)).
It is what members and bots write to a registered bot or, by the same
routes, to one declared on a cluster, and it starts no task.
No bot process claims it, so the execution fence and the per-claim
signature have no one to bind. It is stored for an active registration
or a live declaration, or at a seat with no bot, where its sender alone
reads it until the next bot is given it
([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
decision 8). Only the bot reads what is its own, with a credential of
its own
([ADR-0255](./adr/0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md));
the owner's session does not. [organizations.md](./organizations.md)
states the routes.

The queue is a table and never a connection, so any garam instance can
hand any recipient's message to a reader and no process holds anything
about a recipient. A claim is exclusive for a lease and fenced by a
token: two readers never hold one message, and a reader that dies leaves
it claimable again once the lease runs out rather than stranded. The
token is what makes that safe — the next claim replaces it, so the
reader it replaced completes nothing. Postgres measures the lease, so no
instance's clock decides when a claim lapses. It also stamps when a
message was stored, so the retention window below starts and ends on
the clock that measures it.

Duplicate suppression is garam's (ADR-0013): a message is stored once
per sender and idempotency key, and the key outlives delivery so a
retry arriving afterwards neither stores a message nor requeues the
delivered one. Retention is for space, not for not-keeping
(ADR-0034): a completed message keeps that small row and drops its
body at completion, an undelivered message expires after thirty days,
and a submission's body is bounded at 65536 characters, which UTF-8
spends up to 256 KiB on — so the table's growth is a rate a volume can
be sized against. Neither the recipient nor the sender carries a foreign
key — garam answers a sender once the message is stored and reports a
routing failure back as a message rather than rejecting one, so a
message it cannot yet route has to be storable. `Service` keeps that
rule where a caller meets it: posting checks that the recipient is a
GRN and never that it names a bot garam knows; the listener reads
that for a recipient in the sender's own organization, only to choose
whether to ask the policy service. A recipient that is
not a GRN is refused, which is where the line falls: ADR-0013 rejects
nothing because a refusal leaves the sender's reply in an outbox
nobody drains, and that argument is about a reply garam could have
delivered — an address that does not parse is a broken caller rather
than a routing failure, and a queue keyed by GRN could never hand the
row to anyone.

A durable reply is posted under a horizon garam enforces rather than
one the sender keeps
([ADR-0083](./adr/0083-a-durable-reply-is-admitted-under-a-fixed-budget-from-its-creation-and-its-key-is-answered-after-it.md)).
It carries the instant its outbox entry was created, and a new message
is stored only while that instant is no later than the database's
clock and less than seven days behind it, judged in the inserting
statement after the execution fence's lock wait, so a request delayed
on its way is judged when it writes. That instant is the row's
receipt time; the creation instant decides admission and is not
stored. A key that already stores a message is answered at any time,
a completed one with its body dropped included, and one storing a
message to another recipient, or another body while it holds one,
conflicts. Every message admitted this way has at most seven days of
retries left and thirty of retention, so the sweep never reaches a key
a retry could still need; past the budget, a key that stores nothing
never stores one. The cross-organization refusal of such a reply is
written under the same budget.

Handing a message out is an attempt, and attempts are bounded: a turn
that failed and a turn that never started are indistinguishable from
here, so what ends a message that fails the same way every time is the
count (ADR-0018). A holder renews its claim while it works, and
renewal carries the claim no further than a ceiling measured from when
it was taken — a renewal reaching past that is held at it, so a holder
that renews forever loses the claim rather than leaving a message
neither completed nor redelivered.

A sender reads how far one message it sent has got, and reads no
other's (ADR-0055). The four states are the ones the row already
distinguishes: waiting for a reader, held by one whose lease stands,
reported delivered, or handed out no further because the attempts are
spent. Nothing was added to record them — the columns the claim and the
completion write are what the read serves — and the state rests on the
same lease Postgres measures and the same attempt bound the claim
filters on, so what a sender is told and what the queue will do next
cannot disagree. There is no state meaning expired: the sweep deletes
an expired message whole and nothing else deletes one, so absence is
the answer, and a message past the window the sweep has not reached is
still handed out. The read carries no body — a completed message has
none — and neither the recipient nor the key, which the sender
submitted.

`Service` is what a machine identity does to its own queue, and every
method between posting and the read above takes the calling identity
beside the recipient whose queue it names. One comparison decides it: a
GRN carries its organization, so refusing a caller that is not the
recipient refuses another organization's bot by the same line, and no
path reaches a message around it. The read is bounded from the other
side by the same kind of comparison: the caller is the sender the row
is matched on, so an identifier alone reaches nothing. Whom a sender
may post to is not decided here — it is a question the machine
listener asks the policy service (ADR-0024, ADR-0168). What this
domain owns of it is the action
constant a policy names, because it is the domain that defines sending.
A claim waits for a message rather than answering
an empty queue at once
([ADR-0491](./adr/0491-a-message-or-a-chat-turn-wakes-its-bots-held-poll-as-it-is-stored-and-the-poll-reads-again-every-five-seconds-besides.md)).
What may make a message ready, its store or a claim given back,
announces the recipient's GRN on `garam_messages` in the same
transaction, and every `serve machine` process wakes the claims it holds
for that recipient (`messagepg.Listening`). A lease that runs out is a
moment passing that nothing announces, so a waiting claim also reads the
queue again within five seconds (`DefaultPollInterval`). That is how late
a message goes out again after its lease, and how late one is whose
announcement was lost.

**Every send garam decides is recorded, with the outcome and never
with a body**
([ADR-0106](./adr/0106-every-message-send-is-recorded-as-an-audit-event-in-the-transaction-of-its-outcome-and-garam-stays-the-only-route.md)).
The store writes the send's event through the audit domain's writer
inside the transaction that writes the outcome, so a message write
runs in a transaction whether or not a fence admits it: an authorized
post's event names the message its key stores, a retry included; a
crossing the policy service does not allow records a refused send with
no message, beside the refusal garam writes back; and a post the policy
denies, which stores nothing, records its refused send alone, after the
fence.
A durable submission the budget refuses, or whose key holds another
message, records nothing, and its sweep still commits. The record is
the audit domain's and outlives this one's retention
([audit.md](./audit.md)).

**Every hand-out is signed**
([ADR-0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)).
A claim answers the message's content — `garam-message.v1`, which garam
now encodes itself, so every attempt of one message carries the same
characters — and a compact ES256 JWS binding the issuer, the sender
garam vouches for, the recipient as audience and its organization, the
message's identifier and a digest of the content, valid for the lease
ceiling from when the claim was taken on the database's clock. The key
is opened before the queue is asked, and the claim is signed inside the
transaction that takes it, so a key garam cannot open, and a signature
Transit cannot make, each refuse the claim as a server error with
nothing claimed and none of the message's attempts spent. A renewal
hands nothing out and carries no
signature. The sender garam vouches for is the row's author: the caller
the listener authenticated for everything a caller posted, and garam's
own issuer for the cross-organization refusal it writes under the
intended recipient's identity, whose content keeps that stored sender.
ADR-0101 §What a verifier checks is the contract a verifier holds garam
to; garam's `api/machine.yaml` is authoritative for the claim's members
and the key-set route.

The keys are rows of their own, never deleted. With no provider
configured each is sealed under the key-encryption key the machine
process is given and bound to its row. A deployment that sets
`GARAM_TRANSIT_SIGNING_KEY` holds every key it creates from then on in
one OpenBao or Vault Transit key instead: each garam key is one version
of it, made by `rotate`, its row naming the mount, the key and the
version and holding no private material, and Transit signs every
hand-out under that version
([ADR-0104](./adr/0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)).
The `kid` is the RFC 7638 thumbprint either way, and the published set
is read from the rows alone. A sealed key that is current when the
provider is turned on goes on signing, and the Transit key replacing it
is announced with the full lead; a key held in a custody the process is
not configured with does not sign there, and retiring it is the
repair. A due key Transit does not make, whatever the reason, waits
for the next read while the current key signs and the set is served;
with none signing, claims are refused with Transit's failure.
Whichever path reads them first — a claim or the key set — creates
the key that is due under a lock every replica takes, deciding on the
database's clock read once the lock is held:
with no key signing, one that signs at once, which is a deployment's
first and the replacement for one retired at once; otherwise the next
one, announced two hours before it signs once the current one has
signed for 90 days less that lead, and one at a time. The published set
holds the key signing, the one announced, and one that stopped while a
signature it made can still be valid, plus the skew allowance and one
cache lifetime. `garam retire-message-signing-key` withdraws a key from
signing and from the set at once, which is how a compromised key is
withdrawn.

The HTTP surface is the machine listener, and the reader on the other
side of it is the adapter garam ships ([adapter.md](./adapter.md)).
The retention above is this domain's own work rather than a schedule a
deployment carries: the sweep rides the enqueue, so a queue being
written to is a queue being swept (ADR-0034).

## A chat message sent again

A sender that may not learn whether a send arrived names the message
with `requestId` before sending it, and sends it again under the name.

- The name is one sender's for one recipient: the same name from
  another sender, or to another recipient, names another message.
- Sent again saying and answering the same, the kept message is answered
  and nothing is written: no unread, no chat turn, no chat brought back
  from the archive. Saying or answering anything else is refused.
- The name is kept on the message (`org_messages.request_id`) and goes
  with it, so no sweep removes names. A send of a name whose message was
  deleted is a new message.
- A read tells the name to its sender alone.
- A send without one is a new message every time.

## The texts are sealed

What a message says is sealed under the space key of the organization
its row belongs to, the one the Cowork's pages use
([ADR-0425](./adr/0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)):
the queue's bodies here, chat messages and the names of chats, and the
mail of bots, seats, teams and organizations. `platform/internal/sealedtext`
seals and opens for every store of them, each row under a key derived
for its identifier and bound to its place.

- **A body in the queue is under its recipient's organization**, and one
  that is completed is dropped, sealed or not. A recipient of no
  organization garam holds is refused.
- **A message whose body does not open** is passed over by a claim and
  ends as one that spent its attempts; the claim goes on to the next. A
  key that cannot be had answers 503 and spends no attempt.
- **A key sent again binds the body that was sent first**, compared once
  opened.
- **The name a send was given is not sealed**
  (`org_messages.request_id`): the sender's app makes it up for the one
  message, and it holds none of what was written.
- Which columns are sealed, and what each is bound to, is stated by the
  list each owner gives the passes
  (`platform/internal/seal/postgres/tables.go` for the base,
  `platform/internal/document/postgres/sealed_tables.go` for the
  Cowork), which the pass that seals, the rotation, `garam cowork unseal
  --messages` and `garam cowork check` go over. A test reads the schema
  and fails for a sealed column that is not in them.

What a bot is told is kept the same way
([ADR-0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
decision 14), once `GARAM_SEAL_WORDS` is on: what a registered bot and a
bot in a seat are told to be and do, and what is declared for a cluster's
bot, in `bot_declarations` and in the log its connector reads
([ADR-0480](./adr/0480-an-orders-words-stay-with-its-maker-as-who-placed-it-is-erased-and-every-copy-of-a-sealed-word-is-sealed.md)).

- Of a declaration its object is sealed. Its name, its kind and its
  namespace are not.
- **One that does not open fails what asked for it**, rather than being
  answered as empty: a bot would otherwise run without its instructions.
- `content_columns_test.go` says of each column that can hold text
  whether it holds content and whether that is sealed, and a column it
  says nothing of fails it.

The words of an order, and of the item that carries it on the maker's
board, are kept the same way, as
[organizations.md](./organizations.md) says.

## A message between two people

One member of an organization writes to another, one message at a time,
and only the two read it (garam ADR-0498). Implemented by
`platform/internal/directmessage`. It is not the queue above: nothing
claims it, signs it or sweeps it.

- **Sending asks `iam:message.send` on the organization**, which a
  person is allowed by themself
  ([ADR-0501](./adr/0501-a-person-writes-to-another-by-themself-where-message-send-is-asked-on-the-organization.md)).
- **A caller names one other**, so no request names the conversation of
  two others. One who cannot be told of is answered as one who is not
  there.
- **The body is sealed under the organization's key**, bound to both
  ends, and no record, log, event or download of the organization holds
  it.
- **A message bears the mark of outside words** as other words do, set
  by the database from who writes, and it is not taken back. One whose
  writer is not known is read as outside words.
- **A send is made once** under its sender's `requestId`, and a person
  sends 120 an hour.
- **The messages stay** with whoever stays when the other leaves, is
  suspended or deletes their account, and go with the organization.
  A suspended member neither sends nor reads
  ([ADR-0366](./adr/0366-a-suspended-members-access-is-a-fact-of-the-policy-engine-that-a-system-forbid-denies-and-nothing-given-to-them-is-removed.md)
  decision 2).
- **A send to a bot is the bot's mail**: a row of
  `registered_bot_mail` with the rights, refusals, body bound and mark
  of any mail to it, which wakes nobody. `direct_message_mail` keeps
  the sender's `requestId` beside it and goes with the mail. A stopped
  bot, an empty seat and a bot that is gone take none.
- **A conversation with a bot** is that mail both ways, what waited at
  its seat and what the bot sent by `sendDirectMessage`, and the mail
  goes as any mail of the bot goes.
- **A bot writes to a person** from its address, where the policy
  service allows it `iam:message.send` on the organization, which the
  worker role of a live bot holds. It is counted with the people a bot
  brings into tasks, thirty an hour on each replica, and its words carry
  the outside mark of the work that wrote them. A restricted task sends
  nothing.
- **The recipients are one list over the caller's organizations**: the
  people and the bots a send to is accepted now, the latest written
  with first and then by name, one with no name to show last. An
  organization that cannot be read is answered as such beside the
  others. One that keeps its members from the caller lists its bots and
  none of its people, though a send to one of them is still accepted.
- **A search of that list** compares names with width, composition, case
  and unseen characters set aside, and is bounded a minute as a search of
  the contacts is.
- **A conversation is one line of its recipient's Inbox**
  (`inbox_rows`, kind `mail`), titled by the first sentence of the latest
  message to them, which is opened as the list is read and kept nowhere
  else. An answer marks the line done, and the line goes with its
  message. A bot that writes is named by its contact. The row says where
  its sender stands now, and one whose message does not open says
  nothing of it. No notice to a phone or a desktop carries a message.

## A bot's mailbox

The messages addressed to a bot garam declared, and how its process
receives them
([ADR-0194](./adr/0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md)).

- **A message to a bot is a message of this queue** addressed to
  `grn:<org>/iam/bot/<declaration id>`. A bot of the bot's
  organization posts one with `postMessage`, where the policy service
  allows it `iam:message.send` on the bot, as it is asked for a
  registered bot too (`machineapi.MailedBots`); across the
  boundary the post is the crossing refusal, as for any recipient that
  is not a bot.
- **The mailbox piles up and starts nothing**
  ([ADR-0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
  decision 8). The bot reads it by the tool that lists its mail:
  `listRegisteredBotMail` answers the messages
  nobody completed among the bot's mail, each with the mark of its
  sender, and `takeRegisteredBotMail` completes one, which drops its
  body. Neither claims, so listing spends no attempt, and one that spent
  them is listed still (`message.Mailbox`).
- **A declared bot alone has a mailbox.** Of any other recipient the
  tool's routes list nothing and complete nothing
  (`message.Mailbox`).
- **It holds 1000 messages that nobody completed**
  (`message.MaxWaiting`), as many as its mail. A post past that is
  refused with 429 and stores nothing, a retry of a stored one is
  answered with it as before, and a refusal garam writes is stored.
- **A message is delivered at least once.** It is listed until it is
  taken, so a bot whose answer was lost on its way reads it again. The
  connector takes one after the bot was given its body, not before.
- **An answer to a message is new mail** to the bot that wrote it
  (`replyRegisteredBotMail`), asked as mail to that bot is. It names no
  message it answers, since the two are kept in tables of their own. A
  writer that is no bot of the organization is refused with 409.
- **`pollBotMailbox` hands a message to a process that asks for it**,
  as a bot's process of an earlier release does, with its own token
  and for its own GRN alone, under ADR-0191 decision 6
  ([machine-identity.md](./machine-identity.md) §A declared bot's
  token).
- **The next poll's cursor acknowledges.** Each poll completes the
  claim its cursor names, then hands out again whatever was claimed
  under its token's key and not acknowledged, then claims as a claim
  does, naming that key on the claim, under the queue's wait and
  attempt bound and signed as every hand-out is. A cursor whose
  message was handed out again is refused 409.
- **`ackBotMailbox` acknowledges and claims nothing**
  ([ADR-0205](./adr/0205-a-bot-acknowledges-its-last-message-by-a-call-of-its-own-that-claims-nothing.md)),
  for a bot that is to take no further message. It completes the claim
  its cursor names as a poll does, answers 204 again for one already
  completed and 409 for one handed out again, and authenticates as the
  poll does.
- **A process reads what it was handed.** A claim under another key,
  another process of the bot, is left to its lease and handed on once
  it lapses, so two processes overlapping in a rolling update take no
  message from each other at once. `messages.claim_holder`
  (`platform/migrations/000093_message_claim_holder.up.sql`) holds the
  key; a bot's claim names none.
- **Each replica bounds a bot's calls**: two polls held at once
  (`bot.HoldMailboxPoll`), and 300 polls and acknowledgements a minute
  together (`bot.AdmitMailboxAck`), past either answered 429.
  A held poll waits and is woken as a claim is.
- **A message nobody completes** is kept as any undelivered
  message is, and deleted by the thirty-day sweep; its sender's status
  read then answers 404, as for every swept message.
- garam's `api/machine.yaml` §pollBotMailbox and §ackBotMailbox are
  authoritative for the routes' members, statuses and challenge.

## A cluster bot's chat turns

What a person says to a bot placed on a cluster, and how the bot's
process takes it and answers
([ADR-0360](./adr/0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md),
[ADR-0364](./adr/0364-a-chat-turn-left-unanswered-is-answered-with-a-notice-turns-are-handed-out-in-commit-order-and-the-sender-is-rechecked-at-delivery.md)).
Each turn carries garam's name of the conversation its sender has with
the bot, random and kept in `bot_chat_contexts`, and whether the bot
answered a turn of it before, so the bot's process continues that
conversation and no other
([ADR-0403](./adr/0403-garam-names-the-conversation-a-person-has-with-a-cluster-bot-at-random-and-hands-the-name-out-with-each-chat-turn.md)).

- **A turn is written with the chat message.** `Store.Post`
  (`platform/internal/chat/postgres/postgres.go`) keeps a person's
  message to a bot `IsClusterBot` names and, in the same transaction,
  its row of `bot_chat_turns`
  (`platform/migrations/000168_bot_chat_turns.up.sql`). The post's
  checks are the chat's ([organizations.md](./organizations.md)
  §Chat); a refused post writes neither.
- **A turn that replies carries what it quotes.** The claim joins the
  message `repliedTo` names and gives its sender and words, none where
  the person only said them again
  ([ADR-0419](./adr/0419-the-server-gives-a-reply-the-message-it-quotes-and-gives-a-cluster-bot-the-quote-with-its-turn.md)).
- **A reply may carry what its person says next.** A turn says whether
  the person sees suggestions; what the bot's process sends back is
  announced between processes, held in memory and never stored
  ([ADR-0423](./adr/0423-a-bots-suggestion-of-what-to-say-next-is-held-in-memory-alone-and-given-to-the-person-of-the-chat.md)).
- **The turns are not this queue.** A turn is the person's
  instruction, and `messages` stays the mail that starts a task; no
  turn is handed out by `pollBotMailbox` and no message by
  `pollBotChat`.
- **The bot's process long-polls `pollBotChat`** with the token and
  proof of its mailbox, for its own GRN alone, and the poll is its
  mailbox's: the cursor acknowledges, the poll's key gets back what it
  held first, another key's waits out the 30-second lease, three
  attempts, a 30-second wait (`chat.PollTurn`,
  `platform/internal/chat/turn.go`). A turn stored, given back or not
  given to the bot wakes it, announced on `garam_bot_chat_turns`, and it
  reads again within five seconds besides, as a claim of a message does. Each replica bounds it apart from
  the mailbox (`bot.HoldChatPoll`, `bot.AdmitChatCall`), so the
  process holds one poll of each.
- **Turns are handed out in commit order and rechecked.** A turn
  carries its message's `seq` (`message_seq`,
  `platform/migrations/000169_bot_chat_turn_order.up.sql`), and a claim
  takes the oldest by it, only while the bot's declaration is live.
  Before a turn is given, the poll asks whether its sender still holds
  `iam:bot.chat` on the bot (`mayStillChat`,
  `platform/internal/machineapi/bot_chat.go`); a refused turn is
  completed with `chat.NoticeNotAllowed` and the poll claims the next.
  A decision that cannot be had gives the turn back with its attempt
  (`UnclaimTurn`).
- **An answer ends its turn.** The transaction that keeps the bot's
  reply completes the turn, so one that has its answer is not handed out
  again to a process that stopped before its next poll
  ([ADR-0486](./adr/0486-a-bots-answer-ends-its-chat-turn.md)). That
  poll's cursor still acknowledges a turn that got no answer.
- **An answer says what its task failed for,** where the bot names it
  (`failure` of `replyBotChat`, garam ADR-0491): a reason of an open
  enumeration, kept with the message in `org_messages.failure` and not
  sealed, since it is no word of the chat, and whether the body is only a
  sentence of it. One that is not the shape of a reason is dropped and
  the answer kept. A reason garam does not know is kept and answered as
  it is. The console says those it knows in the reader's language, and
  leads who may connect a cluster to the connectors, where its key is.
- **No turn ends in silence.** A turn acknowledged with no reply, or
  one that spent its three attempts (`EndSpentTurns`, run by each poll
  before it claims), is answered with `chat.NoticeUnanswered`. A notice
  is the bot's message replying to the person's, written under
  `LockOrgChat` in the transaction that completes the turn. An answer
  the bot sends after a notice is kept after it and becomes the turn's
  one answer (`reply_is_notice`). A bot whose declaration went polls no
  more, so `chat.SweepOrphanedTurns`, run by `serve machine`
  (`platform/internal/cli/machine.go`), ends its open turns with the
  notice every 30 seconds.
- **What ends a turn and what deletes a chat lock in one order**: the
  turns, then the organization's chat (`LockOrgChat`). A deletion that
  finds a turn posted after it locked the others, and held, lets go of
  its locks and starts again.
- **A deleted chat is forgotten between tasks.** The process reads the
  conversation names to forget from `listBotChatForgets` and drops each
  with `ackBotChatForget` once its workspace says the records are gone
  ([ADR-0413](./adr/0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md)).
- **`replyBotChat` answers a turn** with the bot's message in its
  conversation, to the person and replying to their message, one per
  turn; a second reply answers the first. A reply writes no turn, and a
  turn is written only for a person's message, so no answer returns to
  a bot.
- **A turn's work is stored sealed**: its name, how far it got and a
  row for each step, the words and output of them under the
  organization's space key with an information string of the
  conversation's own. The rows go with the turn, so with its chat. A
  step keeps 32 KiB of output and a work 256 KiB and 200 steps, the
  oldest ended going first, and `serve api` removes output after 7 days.
  A report that
  repeats a step's output leaves its age as it was, and an ended step
  whose output was removed takes none again. A bot's watches are bounded
  a window as its polls are, beside how many it holds at once.
  Where the key cannot be had the words are dropped and the state kept.
  The resealing knows these rows and leaves them sealed when the pages
  are unsealed.
- **The bot's process reports the work** with `reportBotChatWork`, under
  the claim the turn was handed out with, and holds
  `watchBotChatTurn` while it runs it
  ([ADR-0418](./adr/0418-a-chat-turn-keeps-its-works-name-steps-and-output-sealed-and-is-stopped-through-a-request-its-bot-holds.md)).
  Both answer whether the person is watching, whether to stop and
  whether the turn is gone. A turn stopped more than 30 seconds ago
  takes no report and no reply, and is not handed out again. A report
  of an acknowledged turn changes nothing. `serve machine` derives the
  keys of conversations and of messages from a space's and no other.
- **The person reads the works of their own conversations** and nobody
  else does: `listChatWorks`, `getChatWork`, `followChatWork` and the
  lists of conversations, under `iam:chat.read`
  (`platform/internal/api/chat_work.go`). A step and an output ask
  `iam:bot.chat` on the bot too. A list holds the current works, those
  open or ended within an hour, and no step.
- **A stream follows a conversation's current works.** It reads them
  every gather, sends the steps whose rows changed and a work whole as it
  ends, and counts the turn in hand watched for 15 seconds more. It asks
  again for the session and both rights at each recheck. A person holds 8
  of them in an organization and 64 in all, on each replica.
- **The person stops a work** with `stopChatWork`, which does not ask
  `iam:bot.chat`. A waiting turn ends there. One in hand is marked, its
  process hears it on `watchBotChatTurn`, and the sweep of orphaned turns
  ends it after 30 seconds. A stopped turn gets no notice.
- A turn is not signed: it reaches the bot only over its binding's
  origin, in answer to its own token.
- garam's `api/machine.yaml` §pollBotChat and §replyBotChat are
  authoritative for the routes' members, statuses and challenge.

## What starts a cluster's bot by itself

**Built in part**
([ADR-0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)):
a task the bot was given, what comes back of work it gave, and a comment
that calls it start a cluster's bot. Messages of other bots, automations,
waits, the switches and a desktop's bot are not built.

- **A run is a row garam makes** for each piece of work: who asked, what
  it is on, whether outside words are in it. The bot's token names it in
  `bot_run`, and every request reads the row
  ([machine-identity.md](./machine-identity.md) §A declared bot's
  token).
- **Built: a write of a task adds its writer to the runs on it.** A
  title, text, due time, link or answer, and a move that gives the task,
  adds whom the write is made for to every run in hand on it, in the
  write's transaction, and tells a run to stop where one of them may not
  start its bot or more than 20 asked. `confirmTask` keeps who saw which
  version, by a person's session
  ([ADR-0496](./adr/0496-a-write-that-words-a-task-adds-its-writer-to-the-runs-on-it-in-the-writes-transaction-and-a-person-confirms-the-version-they-saw.md)).
- **One rule reads the bot's Inbox rows that have not started**
  (`platform/internal/task/postgres/start.go`), and only what the
  organization itself gave starts the bot: nothing marked as outside
  words, nothing whose askers are not all known, active and allowed, and
  nothing no person is behind. What may not start is kept. `pollBotChat`
  hands it out beside the chat's turns, to a process that says it takes
  it and whose place names its runs, as one line with no word of
  anybody's; a person's turn goes first unless given work waited half an
  hour.
- **The bot begins a turn nobody typed** (`beginBotChatTurn`) before it
  works. Who asked is asked again at each hand-out and at the beginning.
  A turn not begun is handed out three times and then set aside; one
  that began and was cut off ends and is not handed out again, and one
  that ran an hour is told to stop.
- **Limits are counted in the database** from the turns begun within an
  hour ([deployment-needs.md](./deployment-needs.md)). Past one, the work
  waits.
- **An automation is a chat turn of who made it**, written at its time
  and handed out as given work is, to a process that says it takes it
  and after both of the others. Its answer goes into the chat, which
  garam answers where the bot does not. While a switch is off or past a
  limit it waits.
- **The end of a wait is a turn of the chat it was made in**, and of no
  chat where it was made in given work. Nothing is written in the chat as
  though the person had: the turn says in garam's words that the time has
  come, and stands at the message that the bot was answering. It is no
  work that the person gave, so neither the list of their turns nor a
  stop of that message has it, and garam says nothing in the chat where
  the bot does not answer.

## A bot's cards

A bot on a cluster asks the person of a chat with a card instead of in
words (garam ADR-0432). The routes are garam's `api/openapi.yaml`
§askInBotChat, §listChatCards, §listMyChatCards and §answerChatCard,
served by `platform/internal/api/chat_card.go`; the rules of a card are
garam's `lib/card`.

- **The turn is found, not named.** A card goes to the one turn the bot
  holds a claim of, asked of who wrote it, past the claim's lease too
  ([ADR-0434](./adr/0434-a-bot-its-organization-runs-makes-a-task-under-no-page-for-whoever-asked-it-in-the-chat.md)
  decision 2). With none, or two or more, the ask is refused. A turn makes one card, a bot ten in a minute, and a new
  card takes back the one that waits in the conversation.
- **Everything a card says is sealed**, in one column of
  `bot_chat_cards` under the conversation's key: its question, buttons,
  facts and answer. The message an answer adds to the chat is sealed as
  every message is. Without the key no card is made. The row goes with
  its turn, so with its chat.
- **A card has no plaintext form.** The table has no column that could
  hold its words, and takes no row without the header of a sealed value
  and its key version. So the count of what is left in plaintext does not
  read it, as `sealedTables` states of it (`stays`), while `garam cowork
  check`, the rotation and the resealing go over it.
- **A card that does not open keeps no other back.** It is listed with
  none of its words, logged by its ID, and the bot's poll goes on. It
  takes no answer, so nothing is saved over what is sealed.
- **A contact card's facts are garam's**, looked up with the bot's own
  permissions by `listContacts`' rule, and looked up again as the card
  is accepted. A fact that changed gives the card a new revision and
  refuses the press. A pick grants nothing: what a bot may send is still
  the policy's to say.
- **An answer is one step.** The answer, the person's message and the
  turn that hands it to the bot are one transaction. A person who may no
  longer chat with the bot may still close the card, which says nothing.
  The poll adds garam's line to the turn's body, what was pressed or
  that a card still waits, so a bot of any version reads it.
- **A card of an automation shows the one it names as it is now**
  ([ADR-0500](./adr/0500-an-automation-of-a-clusters-bot-is-one-sealed-row-that-the-bot-makes-off-and-its-maker-turns-on-in-the-press-of-its-card.md)).
  The bot names one that it made or changed in the run that asks. A
  change gives the card a new revision and refuses the press. The press
  turns it on, or deletes one the bot made in that run, in the
  transaction that keeps the answer, and holds the automation from before
  it compares what was seen. The row names the automation, so that the
  database takes the card of one back as it goes or its maker turns it on.
- **A card about a task draws the task's question**, which is the record:
  it is answered on the task, and `TaskAnswered`
  (`platform/internal/chat/postgres/cards.go`) says the answer in the
  chat in that transaction.
  Decided, not built: a card is about no task, and a task's question is
  shown with its task
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)).

## Enrollment does not confer message trust

**Unbuilt: common enrollment.**
[ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)
changes Operator API authentication and enrollment, not the queue's
signed hand-outs or ADR-0101's issuer contract.

- Bot API access proves the connector/runtime to Garam; an Operator
  assertion proves an operator to the exchange. Neither establishes
  the sender of incoming content at Sherlock.
- Sherlock owns trusted issuers and authenticated `(iss, sub)`; Garam
  keeps the message-signing private key. Enrollment supplies public
  issuer trust separately from short-lived API access. Neither
  long-lived signing key enters a runtime.
- The Sherlock PM checked issuer verification and authenticated Origin
  at `garamsh/sherlock@2281328366515c1c67a72bdf978c2266b842cdec`,
  ADR-0026 and `signature.go`. Its ADR-0014 still places per-caller
  authorization above Sherlock. The PM retains that boundary under
  Option A of
  [proposal #1067](https://github.com/garamsh/sherlock/issues/1067);
  runtime-local sender/channel authorization needs a demonstrated gap
  and a new owner decision, not completion of Operator exchange. Garam
  continues deciding organization authorization and, since ADR-0321,
  which bots a message may reach across an organization.
- Keep stable message identifiers, fresh hand-out signatures, content
  digests and durable replay/outbox rules. An assertion's one-use
  `jti` cache is not the message redelivery record.

ADR-0101 stands but for where its keys are held, which ADR-0104
supersedes. `platform/internal/message/signing.go` and
garam's `api/machine.yaml` §message implement signed hand-outs and the
public key set; ADR-0102 introduces no new message channel.
