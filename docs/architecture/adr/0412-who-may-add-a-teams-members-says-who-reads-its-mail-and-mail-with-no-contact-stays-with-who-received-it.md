# ADR 0412: Who may add a team's members says who reads its mail, and mail with no contact stays with who received it

> Status: accepted, decision 1 built; supersedes in part ADR-0394 (of
> decision 8, that who receives is worked out at each read and never
> stored, of decision 10, what a bot that writes is asked of who
> receives, and of decision 16, who may move a team)
> Date: 2026-12-23

The server's side of garam ADR-0411.

## Context

By ADR-0394 decision 8 the mail of a team with no contact is read by
the contact of the team above, worked out at each read. By its decision
16 who may change two teams may put one under the other. So whoever may
change a team, and receives for another, could move the first under the
second and read what others wrote before. `iam:group.update` alone gave
that, and it gives neither a team's members nor its mail otherwise.

## Decision

1. **A change of `parent` and a change of `contact` ask
   `iam:group.member-add` on the team beside what ADR-0394 asks.**
   - The route asks it before the write and hands the store the refusal.
     **The store decides under the organization's lock whether this
     change needs it**, from the row it is about to write: a `parent`
     that is another, or a contact other than the one named.
     So nothing that changes between the question and the write lets a
     change through, and a body that repeats what is there is not
     refused.
   - Taking away a contact who cannot receive now asks it too: one who
     is suspended would come back to the team's mail, and once they are
     not named they do not.
   - Whether the one named can receive is said after it, so a caller
     without the right does not learn who can by naming them.
   - A denial is recorded as any other, also where the store then finds
     that the change needed nothing.
2. **`team_mail` keeps who received a piece that came while the team
   named nobody who could**: the team above and its contact, or that the
   owners and administrators did. It is read by them, by a contact the
   team itself names later, and by nobody else. Where that contact can
   receive for that team no longer, the owners and administrators read
   it.
   - Whether each may be sent it is still asked at every read, as
     decision 10 of ADR-0394 has it.
3. **A bot that writes to a team is asked `iam:bot.read` too on a bot
   that would receive**, beside `iam:message.send` both ways. Mail to
   that bot itself asks it (ADR-0409 decision 3), and a team would
   otherwise be a way to a bot that is hidden from the writer.
4. **An answer to somebody who is of the organization no longer is
   stored and nobody is asked about it.** Nobody reads it. It is how a
   piece that waits for nobody stops waiting.

## Rejected alternatives

- **Asking the policy service inside the transaction**, once the row is
  locked. The lock is the organization's, and a policy service that is
  slow would hold every move and every page.
- **Reading the team first and asking only where the change needs it.**
  Two changes that cross could each be let through by what the other
  replaced.

## Consequences

- Who holds `role-owner` or `role-admin` moves teams as before. A role
  or a policy that gives `iam:group.update` without
  `iam:group.member-add` no longer moves a team.

## Signs the decision was wrong

- Denials of `iam:group.member-add` that no caller was refused by make
  up much of the record.
