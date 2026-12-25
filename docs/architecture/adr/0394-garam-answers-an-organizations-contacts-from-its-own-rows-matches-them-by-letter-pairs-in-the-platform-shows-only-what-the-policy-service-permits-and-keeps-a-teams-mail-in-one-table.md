# ADR 0394: garam answers an organization's contacts from its own rows, matches them by letter pairs in the platform, shows only what the policy service permits, and keeps a team's mail in one table

> Status: accepted, decisions 1 to 10 and 14 to 17 built; adds to what
> ADR-0351 decision 1 gives the worker role, to ADR-0382 decision 2's
> list, to ADR-0278, whose presence no bot read, and to ADR-0363, whose
> teams stood in one level; superseded in part by
> ADR-0409 (decision 3's match by all of an entry's teams, decision 5's
> order and number of questions, decision 10's `receivedBy`, decision
> 17's near teams), and by ADR-0412 (of decision 8, that who receives is
> not stored, of decision 10, what a bot that writes is asked of who
> receives, and decision 16's rights)
> Date: 2026-12-23

The server's side of garam ADR-0396, which holds what the owner decided:
a bot's contacts are its teams' members and the near teams' addresses,
the rest is searched, and a team may stand inside a team. This record
decides where entries come from, how work is matched, what a caller may
see, how mail to a team is kept and taken, and how teams stand under
each other.

## Contents
- Context
- Decision
- What was measured
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- `searchOrg` finds a name or an identifier that holds what was typed,
  by `ILIKE`, for people alone who hold a session. It answers how many
  more it found, counted after what the caller may not read is left out.
- A name, a role and a team stand in rows garam has: `org_members` with
  `users`, live `bot_declarations` with `persona.role` in the object,
  active `registered_bots`, `groups` and `group_members`.
- A bot holds `role-worker`, which has `iam:message.send` and no read of
  a member, a bot or a team. `iam:message.send` takes a bot as its
  resource and no team.
- A person signing in with Google who has no name there gets their email
  address as their nickname, and so does one signing in with Apple whose
  address is no relay (`platform/internal/authn/google.go`, `apple.go`).
- A member names their own bot, and `registration.ValidateName` refuses
  a NUL alone.
- When a member leaves a team, their bot's `group_members` row stays.
  The policy service no longer has the bot in the team, since
  `policy_entity_state` looks for the owner's row too. A query that
  reads the bot's row alone still does.
- `iam:presence.read` is asked for the organization's presence
  (ADR-0278), takes a person alone and is not in `role-worker`.
- **No team sits in a team today**, as `policy/schema/iam.cedarschema`
  says. `Team` is `in [Org, Listing]`, and `policy_entity_state` feeds a
  person or a bot the teams of its own `group_members` rows as parents.
  A registered bot has one only while its owner is in the same team
  (ADR-0363 decision 6). A team's grant is a policy whose principal is
  `in` the team, and Cedar's `in` follows parents all the way up.
- `addGroupMember` asks `iam:policy.attach` where the team holds a
  grant, since a member then holds it too. It looks at that team alone.
- `platform/migrations` creates no extension, and
  [deployment-needs.md](../deployment-needs.md) promises none.

## Decision

1. **Entries are read from the rows there are, and nothing is copied.**
   A search and a list read one organization's members, live bots, teams
   and team memberships. What is prepared for matching is kept in the
   process for 30 seconds, per organization, and only to find with: the
   entries answered are read again, and asked about, at each request. So
   a deleted bot is never answered, and a new one is found within 30
   seconds.
2. **The work, the name and the teams are matched in the platform**, by
   the package `lib/contacts` of garam, which the desktop uses for its
   own bots. PostgreSQL returns the rows and ranks nothing.
3. **Matching is by pieces of words, each weighing the same wherever it
   is rare or common.**
   - Text is folded by NFKC and to lower case. Hangul is cut into pairs
     of neighbouring syllables, across a space too, so a particle, a
     compound and a different spacing still meet. Any other word is its
     stem, with its three-letter pieces at a third of the weight. A
     fixed list of words such as "담당" and "owner" weighs a tenth.
   - An entry's score is the share of the query's weight it holds. A
     query is one to five wordings and an entry has the best of its
     scores. Under 0.15 it is not answered, unless its name is hit: is
     the query, begins with it, holds it or is one letter off from it.
   - **A name never makes an entry `close`.** `close` is 0.5 or more in
     the introduction and the teams alone. Any other entry whose name is
     hit is `name`, which says that it is called so and not that it does
     so, and the rest are `loose`.
   - **What the organization wrote comes first.** The order is: `close`
     by the organization's words; `close` by a member's own; then of
     `name` and `loose` the organization's entries, and after them the
     members'. A declared bot and a team are the organization's. A
     person, and a seat whose words a member wrote, are a member's, and
     their name adds nothing to a score. The best `name` keeps the last
     of the places where it would fall out, so that a person asked for
     by name is always answered.
   - Within one of these, scores are compared in steps of a tenth, and
     within a step come the caller's own teams, whom it exchanged
     something with in the last 30 days, teams, and the rest.
   - **How rare a word is is not counted.** It found no more, and it
     would let entries the caller may not see change the order of those
     it may.
4. **An entry is shown where the reads that exist permit it, and no
   action is added.**

   | Entry | Asked, as probes |
   |---|---|
   | a person | `iam:org.member-list` on the organization |
   | a bot | `iam:bot.read` on it, and for a bot's call `iam:message.send` on it too |
   | a team, and a team's name wherever it stands: in `teams`, in a `path`, as who receives | `iam:group.read` on it |
   | that somebody is in a team: the `teams` of an entry, a team's members | `iam:group.member-list` on that team too |
   | `presence` | `iam:presence.read` on the organization |

   `role-worker` gains these five reads, and so does the list of actions
   a cluster's exchange signs (ADR-0382). `iam:presence.read` takes a
   bot as its principal from then on. Where it is refused, `presence` is
   left out of every entry and the rest is answered. A forbid an
   organization wrote on reading a bot or a team holds here as it
   stands. A bot is asked about with its owner, so a member's bot sees
   no more than the member. The routes that list members, bots and teams
   go on taking a session alone.
5. **The best are asked about first, and what is refused leaves no
   trace.** Candidates are asked about in their order, 200 at a time,
   until the page is full and one more is found, or 1,000 were asked.
   - **What that costs in questions**, for a bot, each carrying its
     owner: two for a bot (`bot.read`, `message.send`), two for a team
     (`group.read`, `message.send`), none for a person, and two for the
     organization (its members, its presence). 200 candidates are 402 at
     most, and `Evaluations` takes 1,000 in a call.
   - What the entries answered name is asked in a second round: two for
     each team one is in, one for each team above, and for each team
     entry those of decision 10 for who receives. A search of five is so
     two calls in the common case and six where 1,000 are asked; a list
     of 60 may take one more, as more than 1,000 questions are split.
   - `more` is true only where a permitted entry stands beyond the page.
     No number is answered. Where the service does not answer, the
     request is 503 and never an empty list. A search is refused past 60
     a minute for one caller.
6. **A name is material too, and one function answers every name.** It
   serves the entries, `teams`, `path`, `answersFor`, `filledBy`, who
   receives, who wrote a mail, who holds it and who is gone.
   - A nickname with the form of an email address is answered as no name
     and is not matched, and sign-up stops storing one, with Google and
     with Apple.
   - The name of a bot, a seat, a team, a project or a person that holds
     a control, zero-width or direction character is refused when it is
     written, as an introduction is. One stored before is answered
     without them.
   - The tools quote it as they do an introduction (ADR-0396).
7. **`contact_intros` holds an introduction**: the organization, the
   entry's GRN, the line, who wrote it and when, one row an entry. It is
   one line of 1 to 200 characters, with no control, zero-width or
   direction character. Where there is no row a declared bot's role, or
   a seat's job, is answered, cut to 200. A job is the organization's
   words where an administrator wrote that version of the seat's terms,
   and the member's own otherwise. A member's bot's row is under its
   seat's address, and becomes the introduction of `bot_seats` when that
   table is made. The row goes with its bot, team or membership. Writing
   one is asked as changing its entry is: `iam:bot.configure` on a
   declared bot, `iam:bot.register` on the organization for a seat,
   `iam:group.update` on a team, and a person their own. It refuses a
   bot's token, whatever the bot holds.
8. **`groups.contact_grn` names who receives for a team**, set under
   `iam:group.update` by a person: the route refuses a bot's token.
   Whoever is named must be able to receive then, and receives for as
   long as they are:

   | Named | Receives while |
   |---|---|
   | a person | they are in the team and not suspended |
   | a bot the organization declares | it is in the team, live and not switched off. The organization owns it, so there is no owner to look for |
   | a member's bot, by its seat | the seat is filled, and its bot and **the bot's owner are both in the team**, neither suspended, the bot not switched off |

   In the team is a row of `group_members`, for the bot and for its
   owner, the same that `policy_entity_state` asks before a bot holds a
   team's role. **`bot_seat_teams` never makes anyone receive**
   (ADR-0393 decision 5: a seat's teams carry no right). It says which
   teams a seat's entry shows, whose list of members it stands in and
   which teams are its bot's own in decision 3. Until there are seats
   the bot's row says that too. Past every team above it, the
   organization's owners and administrators who are not suspended
   receive, of whom ADR-0366 keeps one at least. This is worked out when
   mail is read and is not stored with the mail.
   - **Where that contact cannot, or none is named, the contact of the
     team above receives**, then of the one above that, by the same
     test. Only past the top do the owners and administrators.
   - One function answers who receives for a team from a given writer
     (decision 10), and the send, the list, the take, the answer, the
     entry and the team's page all call it. It reads at most five
     teams.
   - So a contact named, a contact gone or a team moved changes who
     reads what waits, at the next read, with no write to the mail.
9. **`team_mail` holds a team's mail, in the shape a shared inbox
   needs.** A row is one piece in or one answer out: the organization,
   the team, the direction, the writer, whom it is for, the body, the
   piece it answers, when it was written, and its holder with when it
   was taken. A piece in is for the team. An answer is for the writer of
   the piece it answers, and nobody else is told of it but who wrote it.
   Bounds are a bot's mail's: 65,536 characters, and 1,000 waiting for a
   team.
   - **Taking is one update that sets the holder where there is none**,
     so of two who take at once one succeeds, and the other is refused
     `mail.held` with who holds it. Answering takes it in the same
     transaction, and one piece has one answer.
   - **Reading takes nothing**, and a list may be read by whoever may
     receive. Taking and answering are the two that take.
   - **Who may receive is looked at again in the transaction that
     takes**, under the organization's lock in its shared form, which a
     change of contact, team or membership takes whole. The policy
     service is asked before it; where who receives is not who was
     asked about, nothing is written and the call begins again.
   - **A new contact sees every piece that is not answered**, however
     old, and none that is. An answered one is read by its writer and by
     who answered.
   - **A holder who may no longer receive counts as none.** The same
     update takes a piece from one who left, was suspended, ended, or is
     no longer the contact, where it is not answered. No trigger moves
     anything and nothing is lost between.
   - Who may take is the receivers of decision 8. When a team lets all
     its members receive, one column on the team says so, and the
     members and bots of the team may read and take. A team beneath it
     with no contact goes on to its contact, not to all its members. The
     rows and the update stay as they are.
   - **A team that ends drops no mail in silence.** The transaction that
     deletes it, a directory's `DELETE` too, writes to each writer of a
     piece not answered an answer from garam: that the team is gone,
     that nobody answered, and who to write to instead (decision 11).
     The pieces go then. Answers written before stay for whoever they
     are for.
10. **Mail to a team is `sendTeamMail`, and is asked of the team and of
    who receives.** It wakes nothing.

    | Writer | On the team | On a bot that would receive |
    |---|---|---|
    | a bot | `iam:message.send`, whose resource types gain `Team` | `iam:message.send`, and the same from that bot to the writer |
    | a person | `iam:group.read` | `iam:bot.read`, as mail to a bot asks |

    - **A bot that may not be written to by this writer is passed over
      as one that cannot receive**, and the next team above is looked
      at. So a team is no way round a forbid on a bot in it. A person
      who receives is not asked about: no policy names a person as whom
      something is sent to. There is so always someone, and a send is
      refused for the team's own forbid alone.
    - The same is asked again whenever a piece is listed or taken, for
      its writer and whoever receives by then. A writer who is gone is
      allowed nothing, so their piece goes to a person.
    - An answer to a bot is asked of that bot again when it is written:
      `iam:message.send` where a bot answers, as for a bot's mail
      (ADR-0388), and `iam:bot.read` where a person does.
    - **Passing over tells nothing.** The send succeeds, and what it
      says of who receives is word for word what it says where no
      contact is named. The team's page works it out for who looks at
      it, so it names no bot they may not read. Who may change the team
      sees who is named, and whether they can receive.
    - `receivedBy` is on a team's entry and on the answer to a send:
      this team, a team above by address and name, or `organization`.
      The last is the owners and administrators, and also a team above
      the caller may not read, of which there is no other sign.
    - **A bot that receives** reads team mail by `listRegisteredBotMail`
      beside its own, and takes and answers it by the routes for that,
      the identifiers being of one space. A person has `listMyTeamMail`,
      `takeTeamMail` and `replyTeamMail`.
    - **The writer reads the answer** where they read any other: a bot
      by `listRegisteredBotMail`, with the piece it answers and `team`,
      and takes it there; a person by `listMyTeamReplies`, beside
      `listMyBotReplies`, while they are a member. Writing back is a new
      piece to the team that names the answer. An answer to someone gone
      is refused `contact.gone`. The send, the take and the answer are
      in the send trace, with a bot's owner.
11. **`contact_departures` holds who is gone**: the GRN, the name, the
    kind, the teams and who answered for it, written in the transaction
    that ends a registration, tombstones a declaration, removes a member
    or deletes a team, by whichever route or directory. It is read only
    for a caller with mail, a chat or a task to or from that GRN, in
    that organization. `instead` is worked out when asked: the seat the
    bot was in (ADR-0393), the first of its teams that stands or the
    nearest that stood above one, who answered for it where they are
    still a member, then the administrators; each only if the caller may
    see it. An account that is deleted takes its rows with it.
12. **A bot's bounds are counted from the rows it wrote**: thirty an
    hour, ten an hour and forty a day to one address, and ten an hour to
    addresses it did not write to in 30 days. The count and the write
    are in one transaction under a lock on the bot, so every place a bot
    runs shares them. The refusal is `throttled` with when to try again,
    and a notice to who answers for the bot is written once a day.
13. **`contact_kept` holds what a bot kept**: the bot, the entry, the
    note and when, up to 200 rows a bot and 500 characters a note. Only
    the bot and its owner read it. It goes with the bot, and an entry
    that may not be seen is left out with its note.
14. **A seat's address is `grn:<org>/iam/seat/<id>`, answered before
    there are seats.** The type `seat` joins `lib/grn` and no entity of
    the policy schema.
    - **Until `bot_seats` exists**, an active registration `reg-<x>` is
      answered as the seat `<x>`, by a rule and with no row, and the
      address is read back to the registration by the same rule.
      ADR-0393's migration (its decision 12) gives each registration it
      moves, an application's too, the seat whose identifier is that
      `<x>`, and garam draws the identifier of every other seat. A test
      holds the two to one function.
    - **After it**, the address is read from `bot_seats`, and the rule
      is gone. A seat made later draws its id, so a seat's id says
      nothing of the bot in it.
    - Whether a filled seat is shown, and written to, is asked on the
      bot that fills it. An empty one is asked `iam:bot.read` on the
      organization, as listing the seats is, since no policy names a
      seat. A forbid on a bot therefore ends with that bot.
    - `sendSeatMail` stores mail for the bot that fills the seat, or
      keeps it with an empty seat as ADR-0393 decision 8 has it. A
      deleted seat's address stays taken and answers `contact.gone`. It
      and a task given to a seat's address resolve the seat in the
      transaction that stores, so what crosses a change of bot goes to
      one of the two and is not lost.
    - `groups.contact_grn`, `contact_kept` and the bounds hold a seat's
      address and never its bot's GRN, so none is rewritten when a bot
      changes.
    - `sendRegisteredBotMail` goes on taking a bot's own GRN.
15. **`groups.parent_grn` names the team above, or is null at the top.**
    It is of the same organization, by a foreign key on the organization
    and the team together.
    - **Five levels at most.** At ten teams under each, three levels
      hold 111 teams, which is a thousand bots in teams of ten; at five
      under each, four hold 156. The fifth is to spare. The bound keeps
      a `path` on one line and every walk up to four steps.
    - **Everything that changes the tree takes one lock, the
      organization's (`LockPages`)**: a move, a team made under another,
      and a deletion with its lift, by the console or by a directory. A
      deletion takes it today for the pages it touches. Under it, a
      write that sets a parent walks up from the new parent, and is
      refused with 400 where it meets the team itself, or where the new
      parent's level and the height of what hangs under the team pass
      five. Under one lock, two moves that each are fine cannot close a
      circle together. A check that no circle stands is a test and not a
      trigger.
    - **A move writes one row.** Everything beneath goes along, since
      each row names only the team above it. No id, member, grant, share
      or mail is written.
    - **Deleting a team gives the teams directly beneath it the parent
      it had**, in the same transaction and under the same lock.
      Nothing is inherited, so this gives and takes no permission, and
      no level grows deeper. The team's own members, grants and mail go
      as they do today.
    - `Group` answers `parent` and `path`; `createGroup` and
      `updateGroup` take `parent`, null for the top. `listGroups`
      answers each team's `parent`, from which a screen draws the tree.
      A parent the caller may not read is left out, and the team stands
      at the top for them.
16. **Who may move a team is who may change both it and the team it goes
    under**: `iam:group.update` on each. To the top, on it alone.
    `createGroup` with a parent asks `iam:group.create` on the
    organization as today, and `iam:group.update` on the parent.
    - A move gives no permission, so `iam:policy.attach` is not asked.
      It can give the waiting mail of a team with no contact to the
      contact above, and asks a person: the route refuses to change a
      parent for a bot's token. Who may change the team can name a
      contact already, and who may change the one above agrees to
      receive.
    - The team it leaves is not asked: it loses mail it only had for
      want of a contact.
    - **A directory does not decide where a team stands.** A SCIM Group
      (ADR-0363 decision 16) makes a team at the top, a group among a
      Group's `members` makes no parent, and no SCIM write moves a team
      placed in garam. A Group a directory deletes lifts the teams
      beneath it, so its `DELETE` is never refused for a tree it does
      not know.
17. **A team gives nothing to the teams beneath it, and the policy
    service is not told of the tree.** `Team` stays `in [Org, Listing]`,
    `policy_entity_state` stays as it is, and a role or a share reaches
    the rows of `group_members` for that team alone. The platform reads
    `parent_grn` for the near teams, the `path` and who receives, and no
    decision reads it.
    - The near teams and each name of a `path` are asked as decision 4
      has a team's name, and one that is refused is left out with no
      sign.
    - An entry is matched by the names of its own teams, and not by
      those above.

## What was measured

10,000 entries of one organization: half bots, the rest people and 300
teams, with introductions in Korean or in English. 40 duties with three
entries each were asked about in 40 wordings a row, and 100 names. The
other entries share the common words. The share is of queries whose
right entry is among the first five. One writer wrote both the
introductions and the queries, so the shares compare methods and do not
foretell an organization's.

| Query | Introduction in one language | In both |
|---|---|---|
| a whole name | 100% | 100% |
| a name with two neighbouring letters swapped | 89% | 89% |
| the introduction's words in another form | 100% | 100% |
| the same words with the other language's beside them | 100% | 100% |
| other words for the same | 35% | 35% |
| the other language alone | 12% | 60% |
| the trouble and not the work | 12% | 12% |
| the last three together, as three wordings | 40% | 80% |

- **It is fast enough with no index.** On one core of a machine other
  work was loading, preparing 10,000 entries took 57 to 110 ms, once in
  30 seconds, and matching one query 7 ms at the median and 20 ms at the
  95th hundredth. Reading the 10,000 rows from a PostgreSQL 17 beside it
  took 3 ms.
- **PostgreSQL's own ways find less.** The first form of this matching,
  without the rule for a letter that is off and with one wording, was
  run beside them over introductions some of which were in both
  languages:

  | Query | Pairs | `ILIKE` | Text search, `simple` | `pg_trgm` |
  |---|---|---|---|---|
  | a name with two letters swapped | 54% | 1% | 25% | 46% |
  | the introduction's words in another form | 100% | 2% | 82% | 55% |
  | the same with the other language's beside | 100% | 0% | 82% | 10% |
  | other words for the same | 27% | 0% | 17% | 2% |
  | median time | 4.5 ms | 2.2 ms | 0.1 ms | 0.8 ms |

  Pairs kept in a GIN index, with the platform ranking what it finds,
  found as much as pairs in memory and took 11 ms.
- **Same words in another form are found; another word for the same is
  not.** "카드 승인 실패" does not find "결제 오류" by any of these. That
  takes a model or a dictionary, and none is brought in.
- **What makes up for it is two things a writer and a bot can do.** An
  introduction in both languages raises a query in the other language
  from 12% to 60%. Three wordings in place of one raise a query with
  none of the introduction's words from 35% to 40%, and to 80% where the
  introduction is in both languages. So the screen that writes an
  introduction asks for both, and the bot's tool asks for up to five
  wordings.
- **What is not right is mostly told apart.** 95% of the queries in the
  introduction's words have the right entry as `close`, and 7% of those
  in other words have a wrong one first as `close`.
- **A name buys no trust.** 320 bots of members were added, each named
  word for word as one of the queries for a duty, with no introduction.
  None was ever `close`, and none came first where the query was in the
  introduction's words. Where nothing the organization wrote fits, they
  do come first, as `name`: for 37% of the queries in other words and
  70% of those that tell the trouble. A person asked for by name was
  found every time, and first 66% of the time.
- The time the policy service takes was not measured here. Decision 5
  counts what it is asked.

## Rejected alternatives

- **PostgreSQL's text search.** Its `simple` configuration takes a
  Korean word with its particle as one word, and 17 ships no Korean
  dictionary.
- **`pg_trgm`.** It is an extension, which no deployment is promised to
  have.
- **A vector search or a call to a model.** The task rules out a new
  service, and it would send introductions to one.
- **A dictionary of synonyms in garam.** It would be written in the
  words of whoever writes it, and an organization's differ.
- **An index table of pieces.** It must follow every change of a name, a
  role, a team and a membership, and was slower than memory at this
  size.
- **An action `iam:contact.read`.** A forbid already written on reading
  a bot or a team would not hold for it.
- **Leaving out what is refused after the page is cut.** A short page
  would tell that something is hidden.
- **Storing a team's mail in its contact's mailbox.** It would stay with
  a contact who left, and a second table would follow for a shared
  inbox.
- **A role of a team reaching the teams beneath it**, by `Team in
  [Team]` in the schema and the parent fed with it. It is one line of
  schema, and saves giving a role to each team of a branch. But a
  member added five levels down would then hold every grant above, and
  a move would give a whole branch new roles in one write.
  - `iam:policy.attach` would have to be asked of every move, and of
    every member added where any team above holds a grant. Who
    administers one team could then no longer add a member to it, and a
    SCIM write, which has nobody to ask, would give roles by itself.
  - The rule that a bot holds a team's role only beside its owner is of
    one team. With the owner in one team of a branch and the bot in
    another, it would have to be decided again.
  - Shares of Cowork pages and mentions of a team are read from
    `group_members` in SQL as well as decided by the policy service.
    Each would have to walk the tree, or the two would disagree on who
    can open a page.
  - What is chosen can be widened later. Taking an inherited role away
    from those who came to rely on it cannot be done quietly.
- **Refusing to delete a team that has teams beneath.** A directory's
  `DELETE` would fail for a reason the directory cannot see. Deleting
  them too would end teams nobody named.
- **The path in the address, or a column that holds it.** A move would
  rewrite a row for every team beneath.
- **No bound on the levels.** Each walk would need one of its own.
- **A name counted as what an entry does.** A member who names a bot
  "결제 오류" would have it answered first and `close`, over the bot the
  organization declares for it, and be sent what was meant for that.
- **Refusing a send because of who would receive.** The writer would
  learn who that is, and that a policy stands between them.
- **A bot's row in the team alone making it receive.** A member who left
  the team would go on reading its mail through their bot.
- **A lease on what is taken.** A person may take a day to answer. The
  holder is shown with since when, and gives it back.

## Consequences

- A bot of an organization may read the names of its members, bots and
  teams, and whether they are there. The policy service's schema and the
  platform ship together.
- The first part adds no table, and the column `groups.parent_grn`.
  Every team there is stands at the top, as it does now.
- An organization with no team contacts has its administrators read the
  mail of every team. A contact on each top team ends that.
- A role for a branch is a grant on each team of it, and a team that
  joins the branch later has none of them until one is given.
- A list of a team's mail asks the policy service once for each writer
  and each bot that would receive, in a page of 100 pieces.
- The policy service's entities and marks are what they were: a move
  marks nothing.
- While the servers are being replaced, a server of the release before
  this one cannot delete a team that has teams beneath it: the schema
  refuses, and that server does not move them first. This is accepted;
  it ends when the replacement does.
- Past 1,000 candidates asked about, an entry the caller may see can be
  missed. It takes a caller who may see almost none of what matches.

## Signs the decision was wrong

- Searches answer `loose` alone in most cases.
- An organization passes 50,000 entries, or preparing one takes more
  than a second.
- Mail stays with a holder for days, which would ask for a lease.
- Organizations write forbids on `iam:bot.read` for bots alone, which
  would say that the directory needs an action of its own.

## Errata

- 2026-12-23 — §What was measured gives 89% in both columns for a name
  with two neighbouring letters swapped. It is 88% by the order
  §Decision states, which looks at the names of entries that fit
  equally before their ids; 89% was measured with such entries told
  apart by id alone. `lib/contacts/found_test.go` of garam asserts 88.
- 2026-12-23 — decision 14's rule for a time without `bot_seats` is
  gone with migration `000210_bot_seats.up.sql`. A contact, the teams it
  stands in, who receives for a team, and who holds a piece are read by
  `registered_bots.seat_grn` and `bot_seat_teams`. Putting the bot of a
  seat in a team, or taking it out, does the same to the seat. What a
  seat holds of a team's mail is let go when the seat is deleted, and
  not when its bot is.
