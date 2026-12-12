# ADR 0271: Admin holds an overview, members, bots and requests, and People is a directory of the organization's people and bots

> Status: accepted
> Date: 2026-12-13

Drafted for #2809 (the rest of it after ADR-0260's shell), which Part of
#2460 and the owner's mockup 8 specify. It amends
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
decision 3 in one place: what Admin lists.

## Context

ADR-0260 gave Admin one list, Settings with the rest one level down, and
left Overview, Members, Bots and Requests "with the screens that fill
them". Those screens now have data to show: members, pending
invitations, agents, bot registrations (ADR-0251) and bot creation
requests (ADR-0257) are all read by the console already. Chat,
documents, products, the Store and presence have no API (#2816 to
#2820), so no screen of theirs is built.

## Decision

1. **Admin lists Overview, Members, Bots, Requests and Settings,** with
   Settings' lists one level down as before. Each is a section of its
   own, so a section still belongs to exactly one entry:

   | Item     | Route              | What it is                                                                                    |
   | -------- | ------------------ | --------------------------------------------------------------------------------------------- |
   | Overview | `/overview`        | new                                                                                           |
   | Members  | `/members`         | the members list, invitations and roles that was `/people`                                    |
   | Bots     | `/registered-bots` | the registered bots (ADR-0251), no longer under the Bots entry                                |
   | Requests | `/requests`        | the bots the organization asked members to create (ADR-0257), was `/registered-bots/requests` |

2. **Overview shows four figures and what waits on an administrator.**
   People (members, and how many invitations wait), Bots (agents, and
   how many members registered) and Requests (applications to review
   and creation requests asked) and Products (the products, and how many
   items are open on them, linking to Products, ADR-0266). Under "Needs you" it lists each bot
   registration in the `requested` state and each pending invitation,
   with the page that settles it. Every number comes from a read; a
   read garam refused or did not answer is said and its figure shown as
   unknown, never as zero. **Recent** lists the newest five of the
   policy service's audit records (ADR-0176): a policy written, or
   requests it refused, with a link to the whole log; a refused read of
   them is said. The page is Admin's: the server's policy answers
   `iam:org.read` and `iam:org.member-list` to every member, so the
   page reads the caller's role from the member list and refuses a
   caller who is not an owner or an administrator, with the same
   "You can't view" sentence, before it reads anything else. A role that
   cannot be found is refused, as the list column fails closed; a read
   that never answered is said as unreachable, not as a refusal.
3. **Members is Admin's too.** `/members` gives the same refusal to a
   caller who is not an owner or an administrator, since the member list
   it shows is readable by every member and the list column only hides
   the link. Its page, its invitation dialog and its pending
   invitations are worded from the catalogue.
4. **People is a directory,** in the content pane. `/people` lists the organization's people
   and its bots, filtered by the address to people or to bots, each
   linked to their page (`/people/{person}`, `/agents/{agent}`). It
   shows no presence and no work, since none is recorded. A link to
   Members appears where the server does not deny `iam:org.invite`.
   It is not the list column of mockup `OPeople`: that column carries the
   menu and an entry's items (ADR-0260), and the owner's decisions on
   the shell (#2812) keep one column. Presence and "Working on" wait on
   #2820.
5. **The Bots entry lists the organization's bots** (`/agents`), with
   its creating action.
6. **`/members` redirects no more.** The redirect from the former
   Members list now covers a person's page below it
   (`/members/{person}` to `/people/{person}`) and leaves `/members`
   itself to Admin.
7. **Every word is from the catalogue** (ADR-0256), in English and
   Korean: `admin.*`, `people.*`, `shell.admin.*` and `nav.*`.

## Consequences

- **Recent is the audit alone.** The audit records policy writes and
  denials, not the organization's other activity (a member joining, a
  bot registered), so Recent says only that. A feed of the rest is #2839.
- **Mail everyone, and presence dots, are not built:** mail has no
  organization-wide send (#2839), and presence is #2820.
- **Where the Overview differs from the mockup, on purpose.** Two
  header buttons, "Invite a bot" and "Invite people", where the mockup
  has one "Invite people or bots", since each opens the page that
  invites; a pending invitation reads "An invitation as {role} hasn't
  been accepted" with Open, not the invitee's name with Resend, since
  an invitation names no invitee (ADR-0006) and garam has no resend.
- **Members is the people-only list of ADR-0116,** not the mockup's
  list of people and bots with Groups and a Manage action; People and
  Bots hold the bots.
- **Old bookmarks:** `/registered-bots/requests` is now `/requests`,
  and `/people` is a directory where it was the members list.

## Signs the decision was wrong

- **Administrators open `/people` to invite.** The directory should
  carry the invite action.
- **Nobody reads the overview.** Its figures belong on Home.

## Declined

- **One route under two entries.** A section would belong to two
  entries and the list column could not mark where the reader is.
