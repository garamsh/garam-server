# ADR 0392: Each of a bot's six switches is a row garam keeps and a permit it writes, each act is one operation asked of the owner and the bot, and what a bot gives is read from its own declaration

> Status: accepted, not built; amends ADR-0368 decision 3 and ADR-0382
> decision 2
> Date: 2026-12-22

The server's side of garam ADR-0393, which holds what the owner decided:
six switches of what a bot may do to other bots, off at first, done
without asking where on, and never past what the bot and its owner hold.
This record decides how garam keeps a switch, which action and resource
each reaches, and where each limit is judged.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **`Iam::Bot` is already a principal of the actions a bot is managed
  by**, `iam:bot.create`, `iam:bot.configure`, `iam:bot.rename`,
  `iam:bot.place` and `iam:bot.register` among them, and no bot holds
  one: the worker role leaves them out so that no bot makes bots
  ([ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)).
- **One action covers every write of a declaration.** Making, changing
  and deleting a bot on a cluster, giving it a tool and starting its
  workspace all ask `iam:bot.place` on the instance (`declarationCall`
  in `platform/internal/api/instance_declaration.go`,
  `StartBotWorkspace` in `bot_start.go`). Six switches over that one
  action would be one switch.
- **A question a bot asks is asked of its owner too**, and an
  organization's own side is tenant isolation alone
  ([ADR-0367](./0367-the-policy-service-takes-context-actor-before-the-schema-decides-an-organizations-side-by-tenant-isolation-and-records-a-denials-actor.md)
  decision 5). For a bot an organization owns, its own permits are the
  whole of its limit.
- **The platform already keeps an access in its own table and writes the
  policy that decides it**, under a prefix no caller may write: a page's
  shares
  ([ADR-0373](./0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md)
  decisions 2 and 3).
- **A chat with a cluster's bot is an instruction, and every member may
  send one**: `iam:bot.chat` is held by `role-member`, which holds no
  `iam:bot.place`.

## Decision

1. **A switch is a row of `bot_manage_switches`**: the organization, the
   bot's GRN, the switch, who set it and when. No row is off. The bot is
   a live declaration's or an active registration's, and its rows go
   with it, as its `bot_switch_offs` row does, so a bot declared again
   under a freed identifier starts off.
2. **Each row is one permit the platform writes**,
   `manage-<switch>-<hash of the bot's GRN>`, for that bot alone, on
   what is `in` its organization. The prefix `manage-` is reserved as
   `doc-` is: written by the platform with no writer, one fixed text to
   an identifier, refused to every caller. The feed carries it as the
   mark `Iam::BotManage`, and a write answers after the service holds it
   (ADR-0146 item 5).
3. **The switches and their actions.** Four actions join the `Iam`
   manifest, since no action there means the act alone. Each is held by
   `role-owner` and `role-admin`, with `User` and `Bot` as principals.

   | Switch | Actions its permit names | Asked on |
   |---|---|---|
   | Make bots | `iam:bot.create` | the organization |
   | Change other bots | `iam:bot.configure`, `iam:bot.rename` | the bot changed |
   | Start and stop | `iam:bot.switch` (new) | the bot changed |
   | Give connectors and secrets | `iam:bot.give` (new) | the bot given to |
   | Change permissions | `iam:bot.permit` (new) | the bot changed |
   | Delete bots | `iam:bot.delete` (new) | the bot deleted |

   Every permit names `iam:bot.read` and `iam:bot.place` too: the first
   to list the bots, the second because each act also asks where the bot
   is, on its instance. `iam:bot.place` alone opens nothing to a bot
   (decision 4).

   `iam:bot.activate` is not used. It bounds what a hosted operator may
   do for a bot (ADR-0078, ADR-0146), and no role holds it.
   `iam:bot.register` is not either: it also accepts a member's bot into
   the organization.
4. **Each act is an operation of its own, and a bot writes no
   declaration whole.** `api/openapi.yaml` gains `createOrgBot`,
   `changeOrgBot`, `startOrgBot`, `stopOrgBot`, `giveToOrgBot`,
   `takeFromOrgBot`, `getBotManageSwitches`, `setBotManageSwitches` and
   `deleteOrgBot`. Each takes the fields its switch covers and no other,
   builds the next generation from the one that stands, and asks
   decision 3's action and `iam:bot.place` of whoever calls, a person or
   a bot. The declaration routes stay a person's and refuse a bot's
   token.
   - `createOrgBot` takes a name, a role, instructions and a model. The
     rest is the calling bot's own declaration's: its instance,
     namespace, workspace class and engine with its way of signing in.
     It declares no tool, secret, service or host. Where the caller is a
     person or a bot of a PC, it names an instance and a workspace class
     as the console's form does.
   - `changeOrgBot` takes the same four. The engine, its configuration
     files, the workspace, its plugins and its screens are no bot's to
     change.
5. **A write by a bot is judged in one transaction, one at a time in an
   organization.** Under a lock on the organization's bot changes, in
   this order, the first that fails answering:
   1. The bot is not the target: `bot.manage_self`.
   2. The bot's row of the switch stands: `bot.switch_off`, with the
      switch. It is read here and not only through its permit, so that
      off holds before the feed has carried it, and so that the answer
      can say it is a switch and which.
   3. The policy service permits the action and `iam:bot.place` with the
      owner as subject and the bot as actor: `permission_denied`. A
      guardrail of the organization, and a member's lost role, are read
      here.
   4. The target holds nothing the bot does not, for a change, a gift
      and a switch turned on: `bot.target_holds_more`. What a bot holds
      is its rows here, the tools, secrets, services and hosts of its
      live declaration, and the connections whose allow list names it.
   5. What is given is among what the giver holds: `bot.gives_more`. A
      tool, service or host is compared as the whole entry, so one of
      the same name at another server is not the same.
   6. The hour's bound (decision 8): `throttled`.

   A tool with a credential, or a secret, is a name in one namespace of
   one cluster, so it is given only to a bot of the giver's instance and
   namespace. A bot of a PC has no declaration, so it gives connections
   alone.
6. **A person who sets a switch holds `iam:bot.permit` on the bot and
   every action of the switch**, asked of the policy service. That is
   the rule for role links, where a writer links only a role it holds. A
   bot sets one by the same question and decision 5. A person may set
   the switches of a bot declared on a cluster and of a registered bot;
   a bot, those of a declared one alone, since an organization changes
   no member's bot (garam ADR-0309 decision 4).
7. **What was done is `audit_bot_changes`, written in the transaction of
   the change.** It holds the organization, when, who acted, the owner
   they acted for where a bot did, the target with its name as it was,
   the act, and the names of the fields or things. It holds no text of
   an instruction and no value. The declaration routes write it too, so
   a person's changes are in the same list. It is read by
   `listBotChanges` on `iam:audit.read`, and goes with its organization
   and with nothing else. A connection's allow list a bot changes also
   leaves its event of `audit_connection_events`, naming the bot.
8. **A bot declared by a bot keeps `made_by` and the first of its
   line.** The hour's bound of thirty is counted in `audit_bot_changes`
   for that first bot, so making a bot adds nothing to it. `made_by` is
   answered with the bot.
9. **A declared bot has a shown name garam keeps**, `bot_names`, one to
   128 characters, its object's name until one is set. The object's name
   cannot change without being another object. `changeOrgBot` sets it
   under `iam:bot.rename`, the lists and the profile show it, and the
   connector is told it beside the declaration, for what garam tells a
   bot of itself.
10. **Stopping is `bot_switch_offs` with who switched it.** A row gains
    `switched_off_by`. `stopOrgBot` and `startOrgBot` are asked under
    `iam:bot.switch`, and so are the switch-off routes, for people as
    well: this amends ADR-0368 decision 3, and `role-bot-owner` holds
    the new action on the one bot as it holds `iam:bot.register`. A bot
    starts a bot whose row a bot wrote, and a workspace its place
    stopped by itself; one a person switched off is refused with
    `bot.stopped_by_person`. A row from before has no name and counts as
    a person's.
11. **A chat with a bot that has a switch on asks its sender for the
    same actions**, beside `iam:bot.chat`, on the organization: every
    action of each switch that is on. It is asked at the post, and at
    the hand-out where the sender is asked again already
    ([ADR-0364](./0364-a-chat-turn-left-unanswered-is-answered-with-a-notice-turns-are-handed-out-in-commit-order-and-the-sender-is-rechecked-at-delivery.md)).
    The refusal is `bot.chat_manages`. A turn posted before the switch
    was turned on is refused at the hand-out.
12. **The exchange signs the actions of the switches for garam's own
    audience**: `iam:bot.create`, `iam:bot.configure`, `iam:bot.rename`,
    `iam:bot.switch`, `iam:bot.give`, `iam:bot.permit`, `iam:bot.delete`
    and `iam:bot.read` join the list of ADR-0382 decision 2. The tool
    asks for the one its act needs. A token says what it is for and
    grants nothing: the row and the policy are read at the request, so a
    switch turned off is off for a token already signed. `iam:bot.place`
    is asked inside the operation and is in no token.
13. **What ends, ends as it does now.** A member who is suspended or
    leaves is no owner (ADR-0368 decision 5), so their bot is refused at
    the exchange and at the route. The rows stay while the bot does, and
    `getBotManageSwitches` answers beside each whether the owner's side
    permits it now. Turning a switch off, and deleting the bot that had
    it, change no other bot.

## Rejected alternatives

- **The six over `iam:bot.place` with a condition on what changed.** The
  policy text would hold the switch's meaning, an access report would
  name one action for all six, and a person's permit of `iam:bot.place`
  would have to say it covers every kind.
- **A role for each switch and a role link for each row.** Roles are the
  ones a person and a bot may hold (ADR-0351), and six more would appear
  wherever a role is chosen. The writer's rule of role links is taken
  (decision 6) without them.
- **The permit alone, with no row.** The platform would read a switch
  back from policy text, and a switch turned off would hold until the
  feed's delivery.
- **The row alone, with no policy.** A second place would decide what a
  principal may do, which no access report shows and no guardrail
  narrows.
- **Letting a bot write a declaration, and working out from the
  difference which switches it needs.** Every new field of interface 1
  would be allowed to bots until someone sorted it.
- **Reading an organization's owner side from who set the switch.** The
  organization is the owner (ADR-0362), and a bot would stop when an
  administrator changed teams.

## Consequences

- garam's `lib/grn` catalogue gains four actions before this repository
  can (`make -C policy check-gen` compares the two), and the manifest,
  the role table and the permission check follow.
- ADR-0368 rejected an action `iam:bot.switch` because it granted
  nothing that `iam:bot.register` did not. It does now: a bot may be
  given the one without the other. A permit an organization wrote for
  `iam:bot.register` stops switching bots, and is written again for
  `iam:bot.switch`.
- A guardrail an organization writes on any of these actions narrows
  every switch at once, and its access report names the permits.
- Changes to an organization's bots by bots run one after another.
  Thirty an hour for a line keeps that short.
- An organization that turns a switch on for a bot its members chat with
  ends those chats until it is off.
- The bots of an operator, which have no declaration, are no target.

## Signs the decision was wrong

- A switch's row and its permit disagree for longer than a delivery.
- Organizations write guardrails on `iam:bot.place` for bots to narrow
  one switch, which would say the actions are cut wrong.
- `bot.target_holds_more` is most of what a manager bot is answered.
- Members ask why a bot stopped answering them, and the refusal does not
  tell them.
