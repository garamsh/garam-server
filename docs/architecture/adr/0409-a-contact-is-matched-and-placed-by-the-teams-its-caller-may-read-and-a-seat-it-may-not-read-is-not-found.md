# ADR 0409: A contact is matched and placed by the teams its caller may read, and a seat it may not read is not found

> Status: accepted, not built; supersedes in part ADR-0394 (decision 3's
> match by all of an entry's teams, decision 5's order of asking, and
> decision 17's near teams)
> Date: 2026-12-23

## Context

ADR-0394 leaves out what a policy keeps from a caller: the entry, the
name of a team, who is in it. A review of its contract
([garam#3445](https://github.com/garamsh/garam/pull/3445)) found three
ways it still told of one:

- An entry was matched by the names of all its teams. A caller who
  searched for the name of a team it may not read was answered the
  people in it, as `close`, and first.
- Teams "under the same team" are near one another. A caller who may not
  read the team above was shown by that list which teams stand under one.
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
     teams and of those whose name holds a piece of the query. No other
     team adds to a score, so none is asked about.
   - What is prepared for matching and kept for 30 seconds holds each
     entry's teams by their GRN, and is the same for every caller. What
     one caller may read is kept for nobody.
2. **A team whose parent the caller may not read stands at the top for
   that caller**, as `Group.parent` and `path` have had it since
   decision 15. The near teams, the members of the near teams and "all
   beneath" of a search in a team are worked out from the tree so read:
   it is cut at each team the caller may not read, and what stood under
   that one is at the top.
3. **A seat the caller may not read is 404, as one that is not there.**
   To read it is what ADR-0394 decision 14 asks: `iam:bot.read` on the
   bot in it, or on the organization where it is empty. 403 is where a
   bot may read the seat and `iam:message.send` on its bot is refused.
   Whether the bot takes mail is said after both.

## Rejected alternatives

- **Leaving a hidden team out of the answer and only lowering its
  weight.** What is found would still differ by whether somebody is in
  it.
- **An index for each caller.** It would keep what one may read past the
  request, and hold every organization's entries once for each member.
- **Naming the beside teams under a hidden team "beside" with no parent
  shown.** That is what told of the team.

## Consequences

- A search asks once more before it matches where its words stand in a
  team's name or the caller is in a team: two questions a team, which is
  one call for up to 500 teams.
- Somebody who does the work asked for only by the name of a team hidden
  from the caller is not found, or is found as `loose`.
- For a caller who may read no team at the top, the near teams at the
  top are more than stand there. ADR-0394's bound of 30 holds.

## Signs the decision was wrong

- A bot's searches fail for want of a team its organization meant it to
  find people by. The organization forbade reading it, so the answer is
  the policy's to change.
