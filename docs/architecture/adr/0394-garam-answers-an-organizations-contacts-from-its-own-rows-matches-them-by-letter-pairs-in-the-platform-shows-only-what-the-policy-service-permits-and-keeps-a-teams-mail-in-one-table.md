# ADR 0394: garam answers an organization's contacts from its own rows, matches them by letter pairs in the platform, shows only what the policy service permits, and keeps a team's mail in one table

> Status: accepted, not built; adds to what ADR-0351 decision 1 gives
> the worker role and to ADR-0382 decision 2's list
> Date: 2026-12-23

The server's side of garam ADR-0396, which holds what the owner decided:
a bot's contacts are its teams' members and the other teams' addresses,
and the rest is searched. This record decides where entries come from,
how work is matched, what a caller may see, and how mail to a team is
kept and taken.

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
  address as their nickname (`platform/internal/authn/google.go`).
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
   - An entry's score is the share of the query's weight it holds, half
     more for what is in its name. A name that is the query, begins
     with it, holds it or is one letter off from it is raised.
   - A query is one to five wordings and an entry has the best of its
     scores. Under 0.15 it is not answered. From 0.5 it is `close`, and
     `loose` under that.
   - Scores are compared in steps of a tenth. Within a step come the
     caller's own teams, whom it exchanged something with in the last 30
     days, teams, introductions the organization wrote, and the rest.
   - **How rare a word is is not counted.** It found no more, and it
     would let entries the caller may not see change the order of those
     it may.
4. **An entry is shown where the reads that exist permit it, and no
   action is added.**

   | Entry | Asked, as probes |
   |---|---|
   | a person | `iam:org.member-list` on the organization |
   | a bot | `iam:bot.read` on it, and for a bot's call `iam:message.send` on it too |
   | a team | `iam:group.read` on it |
   | the teams an entry names, and a team's members | `iam:group.member-list` on that team |

   `role-worker` gains these four reads, and so does the list of actions
   a cluster's exchange signs (ADR-0382). A forbid an organization wrote
   on reading a bot or a team holds here as it stands. A bot is asked
   about with its owner, so a member's bot sees no more than the member.
   The routes that list members, bots and teams go on taking a session
   alone.
5. **The best are asked about first, and what is refused leaves no
   trace.** Candidates are asked about in their order, 200 at a time in
   one `Evaluations` call, until the page is full and one more is found,
   or 1,000 were asked. `more` is true only where a permitted entry
   stands beyond the page. No number is answered. Where the service does
   not answer, the request is 503 and never an empty list. A search is
   refused past 60 a minute for one caller.
6. **An email address is never a name here.** A nickname with the form
   of one is answered as no name and is not matched, and sign-up stops
   storing one.
7. **`contact_intros` holds an introduction**: the organization, the
   entry's GRN, the line, who wrote it and when, one row an entry. It is
   one line of 1 to 200 characters, with no control, zero-width or
   direction character. Where there is no row a declared bot's role, or
   a seat's job, is answered, cut to 200. A member's bot's row is under
   its seat's address, and becomes the introduction of `bot_seats` when
   that table is made. The row goes with its bot, team or membership.
   Writing one is asked as changing its entry is: `iam:bot.configure` on
   a declared bot, `iam:bot.register` on the organization for a seat,
   `iam:group.update` on a team, and a person their own.
8. **`groups.contact_grn` names who receives for a team**: a member of
   it, set under `iam:group.update`. It receives while it is in the team
   and can act: a person who is not suspended, a bot that is live, not
   switched off and whose owner is not suspended. Otherwise the
   organization's owners and administrators who are not suspended
   receive, of whom ADR-0366 keeps one at least. This is worked out when
   mail is read and is not stored with the mail.
9. **`team_mail` holds a team's mail, in the shape a shared inbox
   needs.** A row is one piece in or one answer out: the organization,
   the team, the direction, the writer, the body, the piece it answers,
   when it was written, and its holder with when it was taken. Bounds
   are a bot's mail's: 65,536 characters, and 1,000 waiting for a team.
   - **Taking is one update that sets the holder where there is none**,
     so of two who take at once one succeeds, and the other is refused
     `mail.held` with who holds it. Answering takes it in the same
     transaction, and one piece has one answer.
   - **A holder who may no longer receive counts as none.** The same
     update takes a piece from one who left, was suspended, ended, or is
     no longer the contact, where it is not answered. No trigger moves
     anything and nothing is lost between.
   - Who may take is the receivers of decision 8. When a team lets all
     its members receive, one column on the team says so, and the
     members and bots of the team may read and take. The rows and the
     update stay as they are.
   - The mail goes when the team does.
10. **Mail to a team is `sendTeamMail`**, asked `iam:message.send` on
    the team for a bot, whose resource types gain `Team`, and
    `iam:group.read` for a person, as mail to a bot asks. It wakes
    nothing. A bot that receives reads it by `listRegisteredBotMail`
    beside its own mail, and takes and answers it by the routes for
    that, the identifiers being of one space. A person has
    `listMyTeamMail`, `takeTeamMail` and `replyTeamMail`. The send, the
    take and the answer are in the send trace, with a bot's owner.
11. **`contact_departures` holds who is gone**: the GRN, the name, the
    kind, the teams and who answered for it, written in the transaction
    that ends a registration, tombstones a declaration, removes a member
    or deletes a team. It is read only for a caller with mail, a chat or
    a task to or from that GRN, in that organization. `instead` is
    worked out when asked: the seat the bot was in (ADR-0393), the first
    of its teams that stands, who answered for it where they are still a
    member, then the administrators; each only if the caller may see it.
    An account that is deleted takes its rows with it.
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
    - **Until `bot_seats` exists**, an active registration
      `reg-<x>` is answered as the seat `<x>`, by a rule and with no
      row, and the address is read back to the registration by the same
      rule. ADR-0393's migration gives each registration it moves, an
      application's too, the seat of that id in place of a drawn one.
      A test holds the two to one function.
    - **After it**, the address is read from `bot_seats`, and the rule
      is gone. A seat made later draws its id, so a seat's id says
      nothing of the bot in it.
    - Whether a filled seat is shown, and written to, is asked on the
      bot that fills it. An empty one is asked `iam:bot.read` on the
      organization, as listing the seats is, since no policy names a
      seat. A forbid on a bot therefore ends with that bot.
    - `sendSeatMail` stores mail for the bot that fills the seat, or
      keeps it with an empty seat as ADR-0393 decision 8 has it. It and
      a task given to a seat's address resolve the seat in the
      transaction that stores, so what crosses a change of bot goes to
      one of the two and is not lost.
    - `groups.contact_grn`, `contact_kept` and the bounds hold a seat's
      address and never its bot's GRN, so none is rewritten when a bot
      changes.
    - `sendRegisteredBotMail` goes on taking a bot's own GRN.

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
| a name with two neighbouring letters swapped | 91% | 91% |
| the introduction's words in another form | 100% | 100% |
| the same words with the other language's beside them | 100% | 100% |
| other words for the same | 32% | 32% |
| the other language alone | 12% | 60% |
| the trouble and not the work | 12% | 12% |
| the last three together, as three wordings | 37% | 77% |

- **It is fast enough with no index.** On one core of a machine other
  work was loading, preparing 10,000 entries took 57 to 110 ms, once in
  30 seconds, and matching one query 3 to 5 ms at the median. Reading
  the rows from PostgreSQL is not in these times.

- **Same words in another form are found; another word for the same is
  not.** "카드 승인 실패" does not find "결제 오류" by any of these. That
  takes a model or a dictionary, and none is brought in.
- **What makes up for it is two things a writer and a bot can do.** An
  introduction in both languages raises a query in the other language
  from 12% to 60%. Three wordings in place of one raise a query with
  none of the introduction's words from 32% to 37%, and to 77% where the
  introduction is in both languages. So the screen that writes an
  introduction asks for both, and the bot's tool asks for up to five
  wordings.
- **What is not right is mostly told apart.** From 0.5 up, 95% of the
  queries in the introduction's words are found and 7% of those in other
  words answer a wrong entry alone; from 0.15 it is 35%. That is what
  `close` and `loose` say.
- The time the policy service takes was not measured here: a search asks
  it one call for the first 200 entries.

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
  role, a team and a membership, to save a read this size does not need.
- **An action `iam:contact.read`.** A forbid already written on reading
  a bot or a team would not hold for it.
- **Leaving out what is refused after the page is cut.** A short page
  would tell that something is hidden.
- **Storing a team's mail in its contact's mailbox.** It would stay with
  a contact who left, and a second table would follow for a shared
  inbox.
- **A lease on what is taken.** A person may take a day to answer. The
  holder is shown with since when, and gives it back.

## Consequences

- A bot of an organization may read the names of its members, bots and
  teams. The policy service's schema and the platform ship together.
- The first part adds no table.
- An organization with no team contacts has its administrators read the
  mail of every team.
- Past 1,000 candidates asked about, an entry the caller may see can be
  missed. It takes a caller who may see almost none of what matches.

## Signs the decision was wrong

- Searches answer `loose` alone in most cases.
- An organization passes 50,000 entries, or preparing one takes more
  than a second.
- Mail stays with a holder for days, which would ask for a lease.
- Organizations write forbids on `iam:bot.read` for bots alone, which
  would say that the directory needs an action of its own.
