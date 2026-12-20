# ADR 0349: The platform deletes the PC places the desktop registered and keeps every instance route for clusters

> Status: accepted
> Date: 2026-12-20

Drafted for garamsh/garam-server#2, the follow-up
[garam ADR-0331](https://github.com/garamsh/garam/blob/4a97a4389baca4f745071efbda4887ac6f7c55ad/docs/architecture/adr/0331-a-pc-is-not-a-place-garam-places-an-organizations-bots-on-and-garam-ships-no-host-connector.md)
decision 5 named. The choice of what to delete is recorded on that issue
as needs-sauce, with this ADR's decision as the recommendation taken.

## Context

- **garam no longer registers a PC as a place** (garam ADR-0331):
  `connector/cmd/host` and the desktop's Connect dialog are gone. The
  dialog installed `garam-bot-connector` in the organization, granted
  the installation bot hosting, created an instance of kind `pc` and
  handed its one-time token to the host connector, which registered,
  took declarations, reported and exchanged bot tokens over interface 4.
- **None of those paths is a PC's own.** `createInstallation`,
  `grantInstallationBotHosting`, `createInstance`, the permission
  checks the desktop made, interface 4's registration, declarations and
  reports, and interface 6's upstream exchange are the ones the default
  cluster's connector and every connected cluster's use. The platform
  never reads an instance's kind: `platform/internal/app` stores and
  shows it as the organization says it.
- **What is a PC's own is the data the dialog left**: instances of kind
  `pc` of `garam-bot-connector` installations, with their keys, tokens,
  declarations and reports, and installations made only to hold them.
  garam ADR-0331 leaves them in their organizations until the platform
  removes them. No connector claims, reports for or exchanges as one
  again.

## Decision

1. **Migration 000164 deletes each instance of kind `pc` of an
   installation of `garam-bot-connector`.** Its keys, registration
   tokens, tokens, contact, declarations, reports, model usage and bot
   tokens go with it by the cascades the schema already holds, and the
   outbox triggers mark each delete for the policy feed.
2. **An installation of `garam-bot-connector` that held such an
   instance and holds no other is deleted with it.** One that also
   holds another instance, or held none, is read as a cluster's and
   stays, with its bot hosting.
3. **The instance routes, interface 4 and the upstream exchange stay
   as they are.** No route, action or kind check is removed or added,
   and the platform still reads no kind: the migration reads `pc` once,
   as the value the desktop wrote.
4. **The app's description names no PC.** `garam-bot-connector`
   connects a cluster garam-bot runs on.
5. **Audit rows stay.** A credential event or connection-token row
   that names a deleted instance keeps naming it.

## Rejected alternatives

- **Delete the routes or actions the issue lists.** Each is the
  cluster's path too; removing one breaks the default cluster and every
  connected cluster, which the issue keeps.
- **Refuse kind `pc` on create or update.** It makes the platform read
  the kind it promises never to read, for a value no caller sends.
- **Delete only the instances and leave every installation.** An
  installation made only to host a PC would stay granted bot hosting
  with nothing to host.
- **Leave the data.** The instances stay listed in the console as
  places no connector serves, and their keys stay valid for an
  exchange.

## Consequences

- An organization that connected a PC finds no PC place in its
  installation's instances, and, where the PC was all the installation
  held, no installation; it installs the app again to register a
  cluster.
- An instance an organization itself labelled `pc` on a cluster
  installation goes too; the label is the only thing the migration
  reads, and a cluster whose record went registers again with a new
  token.
- The way down restores the description and not the rows.

## Signs the decision was wrong

- An organization reports a cluster record gone because it had named
  its kind `pc`.
- A PC place is needed again, which would take a decision reversing
  garam ADR-0331 first.
