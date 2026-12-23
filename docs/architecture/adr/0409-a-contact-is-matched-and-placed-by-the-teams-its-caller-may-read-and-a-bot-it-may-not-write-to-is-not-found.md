# ADR 0409: A contact is matched and placed by the teams its caller may read, and a bot it may not write to is not found

> Status: accepted, built but for `receivedBy`; supersedes in part
> ADR-0394 (decision 3's match by all of an entry's teams, decision 5's
> order and number of questions, decision 10's `receivedBy` and decision
> 17's near teams)
> Date: 2026-12-23

## Context

ADR-0394 leaves out what a policy keeps from a caller: the entry, the
name of a team, who is in it. A review of its contract
([garam#3445](https://github.com/garamsh/garam/pull/3445)) found four
ways it still told of one:

- An entry was matched by the names of all its teams. A caller who
  searched for the name of a team it may not read was answered the
  people in it, as `close`, and first.
- Teams "under the same team" are near one another. A caller who may not
  read the team above was shown by that list which teams stand under one.
- `receivedBy` named a team above that the caller may read. Where a
  hidden team stands between, the entry has no `path`, and the name of a
  team above said that one does.
- Mail to a seat was refused 403 where the caller may not write to its
  bot, and 404 where there is no such seat. A caller who may not read
  the bot was told by the first that it is there.

## Decision

1. **An entry is matched, ordered and given its `match` by those of its
   teams alone that the caller may see it is in**: `iam:group.read` and
   `iam:group.member-list` on the team, the two ADR-0394 decision 4 asks
   before it names a team in `teams`. The same teams say which entries
   are of the caller's own.
   - They are asked before anything is matched, of the caller's own
     teams and of those whose name holds a piece of the query. A team
     whose name holds only words every duty shares ("팀", "team") is not
     asked about. Of the others the 200 whose names hold most of the
     query are, and those past them find nobody.
   - The caller's own teams are those of them it may see it is in.
     Another makes no team near and no entry its own.
   - What is prepared for matching and kept for 30 seconds holds each
     entry's teams by their GRN, and is the same for every caller. What
     one caller may read is kept for nobody.
2. **A team whose parent the caller may not read stands at the top for
   that caller**, as `Group.parent` and `path` have had it since
   decision 15. The near teams, which are answered by their addresses
   alone, and "all beneath" of a search in a team are worked out from the
   tree so read: it is cut at each team the caller may not read, and what
   stood under that one is at the top.
   - **`receivedBy` names a team only where it is this one or stands
     above it in that tree.** Any other is `organization`, one the caller
     may read included. The mail goes where ADR-0394 decision 8 has it.
3. **A bot the caller may not write to is 404, as one that is not
   there**, for mail to a seat and to a bot's own GRN alike
   (`sendSeatMail`, `sendRegisteredBotMail`).
   - A person is asked `iam:bot.read` on the bot, or on the organization
     where the seat is empty (ADR-0394 decision 14). A bot is asked that
     and `iam:message.send` on the bot, and is answered 404 where either
     is refused: the bot is among its contacts only where both are
     permitted.
   - 403 is of the caller alone: it is not of the organization, or its
     token does not carry `iam:message.send`. `sendRegisteredBotMail`
     does not need `iam:bot.read` in the token, so a connector of before,
     whose bots' tokens lack it, goes on sending.
   - Whether the bot takes mail is said after these.
4. **What that costs in questions**, in place of ADR-0394 decision 5's
   counts. A question about a bot carries its owner, and a call holds
   1,000.

   | Asked | Questions |
   |---|---|
   | before a search matches | two for each team named, 400 at most, and two for each of the caller's own |
   | to read the tree, for a list | one for each team of the organization |
   | to read the tree, for a search in a team | one for each team beneath it |
   | the candidates and what is answered of them | as ADR-0394 decision 5 has it |

   A search of five is three calls in the common case and seven where
   1,000 candidates are asked about. A list is one call more than it was
   for every 1,000 teams the organization has: 111 teams are one.

## Rejected alternatives

- **Leaving a hidden team out of the answer and only lowering its
  weight.** What is found would still differ by whether somebody is in
  it.
- **An index for each caller.** It would keep what one may read past the
  request, and hold every organization's entries once for each member.
- **Naming the beside teams under a hidden team "beside" with no parent
  shown.** That is what told of the team.

## Consequences

- A word that stands in the names of more than 200 teams finds people by
  some of them alone. They are found by their introductions as before.
- A bot refused `iam:message.send` on another was told 403 at
  `sendRegisteredBotMail`, and is told 404.
- Somebody who does the work asked for only by the name of a team hidden
  from the caller is not found, or is found as `loose`.
- For a caller who may read no team at the top, the near teams at the
  top are more than stand there. ADR-0394's bound of 30 holds.

## Signs the decision was wrong

- A bot's searches fail for want of a team its organization meant it to
  find people by. The organization forbade reading it, so the answer is
  the policy's to change.
