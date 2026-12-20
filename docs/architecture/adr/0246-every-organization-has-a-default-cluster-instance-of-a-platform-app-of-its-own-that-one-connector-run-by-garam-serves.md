# ADR 0246: Every organization has a default-cluster instance of a platform app of its own, which one connector run by garam serves

> Status: accepted; superseded by
> [ADR-0350](./0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md)
> (the default cluster is removed); amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md);
> superseded in part by
> [ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
> (decision 8, the quota's cap and the egress rates; the rest stands);
> amended by [ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md)
> (a person has a default-cluster instance too, in `user-<id>`, so "every
> organization" is not the only owner of one)
> Date: 2026-12-12

Drafted for #2502. The coordinator reserved 0246.

## Context

- **What the owner decided.** Every organization may make bots on garam's
  default bot cluster, free and with a limit
  ([discussion 9](https://github.com/garamsh/discussions/discussions/9),
  "garam 첫 판 범위" item 1, "Store 범위와 기본 봇 클러스터" item 2).
  It starts on the home cluster (aurora). User work runs in mvmd
  microVMs and leaves only over a network apart from the home LAN, and
  that isolation is a condition for completing the first release. The
  AI cost is the organization's own account or key.
- **What exists.** A bot is placed by writing a declaration on an
  instance of `garam-bot-connector` under `iam:bot.place`, and the bot
  is a principal of the organization its instance belongs to
  ([ADR-0192](./0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md),
  [ADR-0189](./0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)).
  An instance's GRN names one organization, and its installation the
  same one (`instances_grn_ownership`, migration 000088). Bot GRNs,
  the identifier check across agent records and declarations
  (`bot_identifier_free`, migration 000100), the bot token's place and
  the service-token audience all read that organization off the
  instance. [ADR-0237](./0237-the-default-bot-cluster-counts-an-organizations-bot-hours-at-the-bot-token-exchange-and-stops-it-at-a-limit-the-deployment-configures.md)
  meters an instance flagged `metered` and leaves open which instance is
  the default cluster.
- **How the desktop relates.** The desktop's hub stays on the PC and
  joins an organization as one record
  ([ADR-0225](./0225-a-pc-joins-an-organization-as-a-record-of-its-hub-and-shows-it-one-representative-bot.md),
  which keeps ADR-0219 decisions 2 and 4). A bot that runs on the
  default cluster is not that hub's: it is the organization's, and is
  reached by mail and chat like another member
  ([ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 3, #2534).
- **Alternatives considered.**
  - One instance in a garam-owned organization that every organization
    places on. It needs a bot whose organization differs from its
    instance's, which changes every check above and the bot's GRN.
  - One connector per organization, installed by garam. It runs a
    process for each organization, most of them idle.
  - Installing `garam-bot-connector` automatically with a fixed hosting
    policy. It would host bots on every organization's own installation
    too, which ADR-0192 decision 4 leaves to the owner, and the
    organization could uninstall it. A separate app avoids both.

## Decision

1. **Each organization holds one default-cluster instance, of a platform
   app of its own.** A platform app, `garam-default-cluster`, is seeded
   beside `garam-bot-connector` with the same machine operations,
   `requests_bot_hosting`, one instance at most and the fixed policy
   `iam:bot.host`. It is installed automatically in every organization
   ([ADR-0192](./0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
   decisions 3, 4 and 7), written with the organization and, for those
   that exist, by the migration; its instance is made in the same
   statements, metered. The installation is a second one beside the
   organization's own installation of `garam-bot-connector`, which
   stays what the organization installs and removes. A system `permit`,
   `installation-bot-host`, lets an installation holding the fixed
   policy host bots on itself. Nothing amends ADR-0192: its decision 4
   says no install writes bot hosting, and an automatic installation
   holds a fixed policy and writes no `permit`, which is decision 7's
   floor. Nothing about a bot's organization, GRN or token changes, so
   placing, availability and ADR-0237's count work as they do.
2. **The organization uses the instance and nothing else of it.** It
   places and tombstones declarations on it and reads its reports. Of
   the installation, it cannot install it again, uninstall it or revoke
   it: an automatic installation is refused both
   (`ErrAutomaticInstallation`) and only `garam installation revoke`
   stops it. The administrator's `iam:installation.delete` and the
   owner's `iam:installation.update` therefore reach neither the
   installation nor the instance, and the instance routes refuse
   updating, deleting and re-registering it (403). Withdrawing
   bot hosting from the installation, the owner's write that deletes a
   `permit`, answers 403 as well: the fixed policy is no `permit` to
   delete. A `forbid` of `iam:bot.host` is an ordinary policy write
   that no instance route refuses, and it is the organization's one
   way to stop its default cluster: it stops its own and no other
   organization's (held against the real policy service by #2711).
   Until #2722 builds those refusals, #2711 leaves the instance
   changeable by the owner and the administrator, so #2722 merges
   before #2712 and #2713, the deployment does not run the default
   cluster's connector, and no organization is offered the cluster,
   before both have merged; the window costs an organization only an
   instance it was not yet using. Deleting the
   organization removes both.
3. **One connector run by garam serves every default instance.** The
   deployment registers one operator as the default cluster's. That
   operator lists the default instances and obtains a registration
   token for each, and the connector registers one key per instance and
   long-polls each one's declarations as any connector does. No other
   operator, and no person, can read the list or obtain a token. This
   is the only route that reaches across organizations, and it hands out
   registrations, never an organization's data.
4. **A bot, its engine and its tools run inside one mvmd microVM.** The
   owner's condition is that user bots run isolated in mvmd microVMs
   (discussion 9, "Store 범위와 기본 봇 클러스터" item 2), so on the
   default cluster the bot's process, the engine it runs and every tool
   call it makes run in a machine that the Workspace controller of garam-bot's
   manager creates, stops and deletes through mvmd's Machine API
   (#2042, #2304) with the credential `garam`, one machine for each
   bot, with a disk of its own. The connector does not call the Machine
   API; it applies declarations, and the manager's controller makes the
   machine of each `Bot` object it finds. No pod of the cluster runs a user's code.
   What stays in the cluster is the declaration objects, the connector
   and the manager, none of which runs a user's code. Where the
   workspace provider cannot host the bot's process, #2713 stops and
   says so; the bot is not run in a pod instead.
5. **Containment is held by four layers, and the fourth is accepted as
   a limit.**

   | Layer | What it holds |
   |---|---|
   | microVM (mvmd, KVM) | user code of one bot apart from every other: own disk and memory, nothing shared between two machines |
   | network (mvmd host rules, set in `garamsh/aurora`) | what a machine reaches, decision 6 |
   | Kubernetes | each organization's declaration objects in a namespace of its own, with an object-count `ResourceQuota` on its `Bot` objects at the organization's cap of concurrent bots; the quota refuses the object past the cap whatever the connector does. A machine's disk is a fixed size from the manager's configuration, so the cap of bots times that size is the organization's storage cap; there is no separate counter |
   | the connector | maps each default instance to its organization's namespace and refuses a declaration naming another (`conflict`), and holds a service account that writes in every namespace; the manager holds the one mvmd caller credential |

   A defect in the connector can cross organizations, since it holds
   every organization's key and the rights to write in every namespace,
   and a defect in the manager can reach every machine through its one
   mvmd credential. That is the one layer nothing below
   contains; the owner accepts it for the first release, and the
   two-organization tests (#2723) test the connector's code and not a
   boundary. Time counts as ADR-0237 says.
6. **A machine's egress is denied but for the internet and garam.**
   Rules match the destination address, never a name, and a deny is
   evaluated before an allow, so an address in a denied range is
   refused though the internet allow would admit it. The allow is the
   public internet and garam's API and machine listeners; everything
   else is denied. A machine resolves names only through a public
   resolver in the allowed range, never aurora's or the home LAN's, so
   a name that resolves into a denied range reaches nothing. Denied: loopback, `10.0.0.0/8`, `172.16.0.0/12`,
   `192.168.0.0/16`, `100.64.0.0/10`, `169.254.0.0/16` (link-local and
   the metadata address), `fc00::/7` and `fe80::/10`; aurora's node,
   pod and service ranges; the Kubernetes API; mvmd's host addresses and
   its Machine API. A machine reaches no other machine, of its own
   organization or of another's, so organizations share the egress
   network and no address on it. aurora changes only by a pull request
   in `garamsh/aurora`. Whether the rules hold can be seen only on the
   owner's cluster, so the issue that sets them carries `verify-on-pc`.
7. **Nothing runs privileged.** The connector and manager pods run
   under PodSecurity `restricted`: no `privileged`, no `hostPath`, no
   `hostNetwork`, no container-runtime socket. KVM is a device of the
   mvmd host, outside the cluster, and no pod is given `/dev/kvm`.
8. **An organization's AI key stays the organization's.** garam holds
   none and the default cluster has no shared one. How a key reaches
   only that organization's machine is decided by its own ADR (#2715),
   and until then a default-cluster bot has no engine key of its own;
   #2502 closes when it has.

This amends ADR-0237 in part: the default cluster is the set of
instances of the `garam-default-cluster` installations, each metered,
and the deployment's `garam bot-usage meter` stays for any other
instance. It leaves ADR-0192, ADR-0219 decisions 2 and 4 and ADR-0225
as they are.

## Consequences

- An organization with no cluster of its own makes a bot and it runs,
  with nothing installed by the organization.
- garam holds one installation, one instance and one key for each
  organization; the list route pages.
- The default cluster's connector is new code that holds many
  identities in one process, so a defect there is shared by every
  organization (decision 5).
- The default cluster rests on the Workspace controller hosting a bot's
  process in a machine, which #2042 and #2304 build; until they do,
  nothing is placed there.
- A bot on the default cluster has no engine key until #2715, and the
  desktop's chat with an organization's cluster bots (#2534) follows
  the default instance.
- An organization's own installation of `garam-bot-connector` and its
  instances are untouched by this.
- ADR-0237's "which instance is default" is answered.

## Signs the decision was wrong

- Organizations ask to place a bot on another organization's cluster or
  on one shared instance, which means the bot's organization and its
  instance's were wanted apart.
- The count of default instances makes the connector's long polls or
  the list route slow, so one instance for every organization costs
  more than it saves.
- A bot reads or writes another organization's namespace, disk or
  secret on the default cluster, or a machine reaches an address
  decision 6 denies or another machine.
- The workspace provider cannot host a bot's process, so decision 4
  cannot be built and the default cluster needs another isolation.
