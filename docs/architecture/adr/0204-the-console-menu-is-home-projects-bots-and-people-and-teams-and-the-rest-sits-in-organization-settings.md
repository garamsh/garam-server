# ADR 0204: The console menu is Home, Projects, Bots and People & teams, and the rest sits in Organization settings

> Status: superseded in part by ADR-0224 (the sidebar)
> Date: 2026-12-05

Drafted for #2179, which reserved this number. It supersedes
[ADR-0116](./0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
in part, in one place: the sidebar it set, Home, Projects and
Organization. The rest of ADR-0116 stands: People and agents are two
lists, and a page explains only what is not self-evident.

## Context

On 2026-12-05 the owner directed (#2179) that the console's menu hold
what a person opens daily, and that what an administrator sets up sit
together. Of the mockups drawn for it the owner picked the one with
four entries and Organization settings. The screen word for an agent
is Bot, for an installation App, for an instance Place, and the
operators, hosts and app instances a bot runs on are all places. The
rename of code identifiers is #2091's, not this decision's.

## Decision

**The sidebar is Home, Projects, Bots and People & teams.** People and
Teams are two tabs of one entry, each keeping its own address.

**Organization settings holds the rest,** reached from one link at the
foot of the sidebar: General, Places, Apps, Permissions, App access
(was Consents) and Audit log, listed beside each of those pages.

**Places is one list.** `/places` replaces `/operators` and `/hosts`
and lists a row per cluster, per PC, per PC waiting to join and per
app instance, with its kind and status. Each row opens the page that
already held it, and an operator's pages move under `/places`.

**The former addresses redirect.** `/operators` and every address
under it go to `/places`, as `/hosts` does; `/members` goes to People.

**A section the server denies the caller is left out** of the sidebar,
of Organization settings and of the palette, as before, and the
sidebar says which.

## Consequences

**The list shows less per cluster than the operators list did.** The
images each reported stay on the cluster's own page; the list says
when it last made contact.

**The list shows no spent, withdrawn or expired approval.** A join
request is listed while it can still be used.

**No pending-work badge is drawn.** The mockup puts one beside
settings, but nothing garam records waits on an administrator yet. It
comes with join requests.

**One page reads many sources.** Places asks for operators, host
approvals, supervisors, apps, installations and each app's instances.
A source refused or unanswered is said, and the page then shows no
count.

## Signs the decision was wrong

- **Places is opened daily.** A page behind Organization settings that
  people open as often as Bots belongs in the sidebar.
- **Readers filter Places by kind first.** One list would then be
  three, as operators and hosts were.
- **The many reads make Places slow.** Instances are asked app by app
  and contact instance by instance.

## Declined

- **Keep Organization as a sidebar group.** It is ADR-0116's. Its
  entries are set up once and read rarely, beside two a person opens
  daily.
- **Tabs for the three kinds of place.** A reader looking for where a
  bot runs does not know the kind first.
