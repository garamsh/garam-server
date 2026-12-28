# ADR 0422: An organization is deleted as its owner was shown it, once its clusters deleted its bots, and what others hold stays

> Status: accepted; decisions 5 and 9 superseded in part by
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (a service's rows go by its answer, and a deletion does not lapse once
> one was asked; not built)
> Date: 2026-12-25

## Context

An organization is not all its own. Others hold a part in what it has:

- An order is a record of who placed it as well, with the conversation
  and the files they were handed.
- An app of the organization is installed in others, whose bots work
  through it.
- A send between two organizations is on the record of both.
- A bot declared on a cluster runs on that cluster, with its storage.
  The connector deletes both when garam tells it to, which takes an
  organization that is still there.
- An app connection is a grant at another company, which only that
  company ends.

An owner decides on a count of what the organization holds, read when
the page was opened, and who belongs to it may change until they press
the button.

## Decision

1. **An order stays with who placed it.** Deleting the maker leaves the
   order with its conversation and its files, naming the maker's former
   identifier and `makerDeleted`. Its orderer reads it, downloads its
   files and withdraws it while it is open. A message and a request for
   changes are refused with `order.maker_deleted`, since nobody reads
   them. An order the organization or a bot of it placed with itself is
   its own and goes. Nothing is decided by the former identifier, which
   may name another organization later.
2. **The owner is shown what the deletion reaches past the
   organization.** `getOrgDeletionPreview` names each of its apps that
   others installed, with how many, and how many bots they run through
   it, which stay on their clusters; each cluster that still runs what
   garam declared there, with how many bots and whether it can be told
   to delete them; and how many orders stay. Among what goes it counts
   the documents and files, which nothing brings back.
3. **An organization an app was taken from reads why.** Uninstalling
   for another organization records the app's name, its owner, whether
   the app was deleted, made private or lost its owner, and how many
   bots are left on that organization's clusters, in the transaction
   that uninstalls. `listOrgEvents` answers it. An owner is said to be
   deleted once it is: until then the app reads as deleted.
4. **The deletion is of what was shown.** The preview answers a
   `confirmation`: a digest of the members and of the organizations that
   installed each app, and the clusters that could not be told. The
   deletion compares it under the organization's row lock and refuses
   with `org.changed` where one of them is another. It is optional.
   Without one, garam deletes an organization only where the caller is
   its one member, no app of it is installed elsewhere and every cluster
   can be told.
5. **Nobody joins while it is deleted.** Beginning a deletion records
   who was a member. Until it ends, or for ten minutes, a membership, an
   installation of or into the organization, an app connection and a
   declaration on its clusters are refused with `org.deleting`, by
   triggers that take the organization's row in the mode the beginning
   excludes. The last statement deletes the organization only where
   nobody is a member who was not one then. The database refuses to
   delete one whose deletion was not begun so or lapsed, or that the
   deleting transaction does not name, whoever asks.
6. **The clusters delete first.** Every declaration on the
   organization's clusters is deleted, and garam waits until each
   reported its objects gone, for 20 seconds a request. After that it
   answers `org.clusters_busy`: nothing is undone, and the same request
   goes on from there.
7. **A cluster that cannot be told does not hold the deletion back,
   where the owner was shown so.** One cannot be told where it made no
   contact within its interval, only reports, or is at a deletion for
   longer than five minutes. Its declarations are deleted as well, so
   that it deletes them should it come back in time. A cluster that
   became so after the preview is `org.changed`, not a silent loss.

8. **The right is asked again before what cannot be given back.** The
   caller is an owner when the deletion begins, when its apps end, and
   right before the organization goes.
9. **What the organization alone holds goes with it**, whether or not a
   foreign key says so: its messages, sent and received, its bots' work
   on tasks with its record, and, in the policy service, its role links
   and guardrails with every version. A policy written for a deleted
   organization is refused. **What two organizations hold stays with the
   other:** the event of a send between them is deleted with the last of
   the two. This supersedes the part of ADR-0106 and ADR-0201 that
   deletes it with the first. Because policies go with the organization
   for good, an organization the policy service refuses to store is not
   deleted there for that, and keeps what it held: this supersedes
   ADR-0140 decision 11 for organizations.
10. **An app connection is revoked at its provider first**, as
    disconnecting it does and as garam ADR-0420 decision 4 has it for an
    account. Each is asked for every connection and has two seconds for
    one; a provider that fails or does not answer does not hold the
    deletion back. A connection finished meanwhile is refused, and its
    tokens are revoked.
11. **A stored file is deleted from the object storage seven days after
    its row**, as every deleted file is, so that a restored database
    finds what it names.

## Consequences

- A deletion may take several requests. One that was refused as busy has
  deleted the bots it reached, so an owner who changes their mind has
  the organization without them.
- Ten minutes after a deletion that did not finish, people join again.
  The next one begins with what the preview answers then.
- A bot declared in the seconds before the deletion may be missing from
  the report that ends the wait, and its storage then stays on the
  cluster.
- What stays on a cluster that cannot be told is its administrator's to
  delete. The preview is where garam says so; nothing holds it later.
- An organization that ran bots through a deleted app reads how many are
  left. garam does not delete them: they are its own, on its clusters.
- Undoing migration 000216 is refused where an order was kept, since the
  schema before it has no place for one.
- An api from before migration 000216 cannot read an order whose maker
  is gone. It deletes no organization either, by decision 5; once one
  that left an order was deleted, the api is not taken back to it.
- The steps an order's item took go with the maker's board. The
  conversation, the result and the files are what stays.
- A caller from before the `confirmation` is refused for an organization
  with more than one member and has to read the preview.

## Rejected alternatives

- **Delete on a cluster after the organization is gone.** It keeps a
  token and an instance alive with no organization to own them, for as
  long as the cluster is off.
- **Hold the deletion until every cluster answered.** A cluster that was
  thrown away would keep its organization for good.
- **Copy the order for its orderer.** Two records of one conversation,
  and the files stored twice, to say what one record without a maker
  says.
- **Ask the installing organizations first.** An owner may delete their
  app; what the others need is to know that it happened and why.
- **Lock the organization from the preview on.** Opening a page would
  keep people from joining.

## Signs the decision was wrong

- Owners meet `org.changed` repeatedly for an organization that people
  join all the time, and cannot delete it.
- `org.clusters_busy` is answered for clusters that are well: deleting a
  bot's storage takes them longer than five minutes.
- Orders of deleted makers pile up open, because nobody withdraws them.
