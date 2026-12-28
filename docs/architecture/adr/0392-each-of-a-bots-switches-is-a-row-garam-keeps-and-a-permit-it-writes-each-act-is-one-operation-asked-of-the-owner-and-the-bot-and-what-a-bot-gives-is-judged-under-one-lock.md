# ADR 0392: Each of a bot's switches is a row garam keeps and a permit it writes, each act is one operation asked of the owner and the bot, and what a bot gives is judged under one lock

> Status: accepted, not built; amends ADR-0368 decision 3 and ADR-0382
> decision 2; amended by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (decision 7's table is `org_changes`)
> Date: 2026-12-22

The server's side of garam ADR-0393, which holds what the owner decided:
switches for what a bot may do to other bots, off at first, done without
asking where on, and never past what the bot and its owner hold. This
record decides how garam keeps a switch, which action and resource each
reaches, and where each limit is judged. It carries the findings of two
security reviews.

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
  `StartBotWorkspace` in `bot_start.go`). The switches over that one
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
  send one**: `iam:bot.chat` is held by `role-member`. So is
  `iam:bot.create`, while `iam:bot.place` is not.
- **A bot switched off goes on working.** The exchange and garam's own
  routes read `bot_switch_offs` (ADR-0368, ADR-0374), and nothing tells
  the bot's place, whose process, workspace and model calls go on.
- **What a bot may reach is in many tables.** Its declaration holds its
  tools and secrets; an allow list, a role link, a team, a project, a
  lead and a page's share are each their own. Members, teams, page
  shares and a declaration's end are written under one lock of the
  organization, taken before any row (`LockPages` in
  `platform/internal/org/postgres/queries.sql`). A declaration's
  writing, a connection's allow list and a team's roles are not.
- **What an organization writes in the policy service is in another
  database**, which the service alone opens: role links, permits and
  forbids. No lock of the platform's reaches it. The platform is the
  only one that calls for such a write.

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
3. **The switches and their actions.** Five actions join the `Iam`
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
   | Manage bots with more rights | `iam:bot.manage-stronger` (new) | the bot reached, beside the act's own |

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
5. **A write by a bot is judged in one transaction, under the
   organization's one lock, which every write giving a bot something
   takes too.** It is the lock there is, `LockPages`: exclusive, the
   first thing its transaction does, before any row. No second lock is
   added, so there is one order and nothing to take in a circle.
   - **Each write takes it in its own code, and no trigger does it
     instead.** A trigger for a statement does not know the
     organization. One for a row runs with the row held, and waits in a
     circle with an act that has the lock and wants that row.
   - **These come to take it:** a declaration's every write, before the
     instance's row; a connection, its allow list and its end; a team's
     and a project's roles; what a team is given; a bot's switches; and
     its row of `bot_switch_offs`. Members, the members of teams and
     projects, page shares and their listings, moves, a tombstone and
     the end of a registration take it now.
   - **What the policy service holds is fenced by a count.** Before the
     platform asks it for a write of a role link, a permit or a forbid,
     it opens a row of `org_policy_writes` under the lock. After the
     answer it closes the row and adds one to the organization's count,
     under the lock again. A row whose answer never came is open until
     the call's deadline and a margin have passed, and then counts as a
     write made.
   - **The policy service is asked before the lock is taken**, so none
     is held over a call: decision 3's question, and what the
     organization wrote there that names the target. The act notes the
     count first. Under the lock, where the count moved or a write is
     open, it lets go and asks again, three times at most, and is then
     refused `bot.busy`. A revert is held so now (ADR-0380 decision 4).
   - **Two tests hold the rule.** In the test database each table of the
     list has a trigger that takes nothing and fails a write whose
     transaction does not hold the lock, and taking the lock fails where
     the transaction already has a row; every integration test runs
     under both. Another reads the schema and fails on a table with a
     column for a bot or a principal that is in neither the list nor a
     list of those that give nothing, with the reason.

   The act reads the rest under the lock, builds the next generation
   from the one it read there, and writes. In this order, the first that
   fails answering:
   1. The bot is not the target: `bot.manage_self`. A registered bot is
      not either: `bot.not_declared`.
   2. The bot's row of the switch stands: `bot.switch_off`, with the
      switch. It is read here and not only through its permit, so that
      off holds before the feed has carried it, and so that the answer
      can say it is a switch and which.
   3. The policy service permits the action and `iam:bot.place` with the
      owner as subject and the bot as actor: `permission_denied`. A
      guardrail of the organization, and a member's lost role, are read
      here.
   4. For a change, a gift and a switch turned on, the target holds
      nothing the bot does not: `bot.target_holds_more`. Two parts:
      - **Compared, each as a whole entry:** switches, tools with their
        server and credential, secrets, services, hosts, the connections
        whose allow list names the bot, engine accounts and paid keys,
        and workspace class. A tool of one name at another server is not
        the same. A secret and a tool with a credential are the same
        only in one namespace of one instance.
      - **Not compared:** a role link beside the one every bot has, a
        team, a project, a lead, a page shared with it, a plugin, a
        screen target, a file of its engine's configuration, and a
        permit the organization wrote that names it. A target with any
        is refused, whatever the bot has. One page is no such page: that
        of a task, shared alone, which this bot made, whose assignee is
        still the target by this bot's giving, which is not done, and
        which this bot may read now.
   5. What is given is among what the giver holds, compared the same
      way: `bot.gives_more`. A bot of a PC has no declaration, so it
      gives connections alone.
   6. The hour's bound (decision 8): `throttled`.

   **With "Manage bots with more rights" on, step 4 asks something
   else:** `iam:bot.manage-stronger` on the target with the owner and
   the bot, and that neither "Change permissions" nor this switch is on
   for the target, which answers `bot.target_manages`. Steps 1, 2, 3, 5
   and 6 stand.

   **A person's whole write of a declaration names the generation it was
   read at**, and one that moved is refused `declaration.changed`, so
   that it does not undo a bot's act it never saw. **A declaration a bot
   has made or changed once takes no write that names none**:
   `declaration.generation_needed`, from then on, whoever changed it
   since. Else a client of before would give back a secret that was
   taken. The mark is the declaration's own, `bot_changed_at`, and
   nothing clears it. A client of before goes on writing those no bot
   has touched.
6. **A person who turns a switch on holds `iam:bot.permit` on the bot
   and every action the switch's acts ask, `iam:bot.place` among them.**
   A person who turns on the last one holds, on the organization, every
   action of this table, `iam:bot.place`, `iam:org.update` and
   `iam:policy.attach`. **That is not all that giving a bot anything
   takes.** A role link is written only by who holds that role, and a
   page's share asks `document.manage` on that page, which a page shared
   only to those listed may give to neither an owner nor an
   administrator. So the bot can come to use, through a target, a page
   the person who turned the switch on may not open, and the screen says
   that it can. A bot sets one by decision 5. A person may set the
   switches of a bot declared on a cluster and of a registered bot; a
   bot, those of a declared one alone, since an organization changes no
   member's bot (garam ADR-0309 decision 4).

   **A person who turns on "Change permissions" or the last one for a
   bot that a bot has changed is shown it first.** The target check of
   decision 5 reads the moment alone: a bot could write its words into
   this one, and wait for a person to give it the switch. So where
   `bot_changed_at` is later than the last time a person confirmed it,
   or no person has, `setBotManageSwitches` is refused
   `bot.changed_by_bot` with who changed what and when and the
   generation that stands. It is taken when it names that generation,
   which is kept as confirmed. The screen shows the changes and the role
   and instructions as they are now.

   **Turning one off asks `iam:bot.permit` alone**, and is done when the
   row is gone. A `forbid` on any other action cannot hold a switch on,
   and a permit not yet taken back opens nothing, since step 2 reads the
   row.
7. **What was done is `audit_bot_changes`, written in the transaction of
   the change.** It holds the organization, when, who acted, the owner
   they acted for where a bot did, the target with its name as it was,
   the act, and the names of the fields or things, and no value.
   - A change of a role or instructions keeps the text it replaced in a
     column `listBotChanges` does not answer. `getBotChange` answers it
     to who holds `iam:bot.configure` on the target.
   - A bot's act keeps the people whose chat turns it had been handed
     and not answered then. It is answered as "in hand at the time",
     since garam knows its turns and not which one a call came from.
   - The declaration routes write it too, so a person's changes are in
     the same list. It is read on `iam:audit.read`, and goes with its
     organization and with nothing else. A connection's allow list a bot
     changes also leaves its event of `audit_connection_events`, naming
     the bot.
8. **The bound is a line's.** A declared bot keeps `made_by`, and
   `line`, the first bot of its line: its maker's where a bot made it.
   Where a bot turns a switch on for another, that one's line becomes
   the giver's. The thirty an hour are counted in `audit_bot_changes`
   for a line, so neither making a bot nor giving it a switch adds to
   them. A line is the identifier of a bot and stands after that bot is
   deleted. A person who turns a switch on changes no line. `made_by` is
   answered with the bot.
9. **A declared bot has a shown name garam keeps**, `bot_names`, one to
   128 characters, its object's name until one is set. The object's name
   cannot change without being another object. `changeOrgBot` sets it
   under `iam:bot.rename`, the lists and the profile show it, and the
   connector is told it beside the declaration, for what garam tells a
   bot of itself.
10. **A stop is garam's own state, the row of `bot_switch_offs`, and a
    word garam writes into what the place is given.** The row is read by
    the exchange and garam's own routes, as it is now, so they refuse at
    once. The word is what the place applies: it ends the bot's process,
    its workspace and so its turns and its calls of a model, and it
    holds until it is taken away.
    - **No writer of a declaration says it.** garam sets the word from
      the row in every generation it stores, in the transaction that
      writes either, and a body that has it, or has it not, changes
      nothing. So a client of before that writes a declaration whole
      neither starts a stopped bot nor stops one. `workspaceStart` is
      refused `bot.stopped` while the row stands.
    - The word is interface 1's to add, with its conformance and a
      release (garamsh/garam#3246). garam-server#138's button and garam
      #3226's are this operation, `stopOrgBot` and `startOrgBot`, and
      not another. On a cluster whose place reports a release without
      the word, both are refused `bot.stop_unsupported`, rather than
      answered as done.
    - The row gains `switched_off_by`. A bot starts a bot whose row a
      bot wrote, and a workspace its place stopped by itself
      (`workspaceStart`). One a person stopped is refused with
      `bot.stopped_by_person`, and a row from before counts as one.
    - It is asked as `iam:bot.switch`, and so are the switch-off routes,
      for people as well: this amends ADR-0368 decision 3.
      `role-bot-owner` holds the new action on the one bot as it holds
      `iam:bot.register`. **A policy that forbids `iam:bot.register`
      goes on forbidding this:** until no stored policy names it so, the
      service is asked whether a forbid on `iam:bot.register` reaches
      the caller, and one that does is answered as a denial that names
      it, never as done.
11. **Only a person who could do it themselves tells a bot that manages
    what to do.** Where a bot has a switch on, its sender or giver is
    asked, beside what is asked now, for `iam:bot.permit` and every
    action that any act of a switch that is on asks, `iam:bot.place`
    among them. `iam:bot.create` alone, which every member holds, is
    never enough.
    - **A chat** is asked at the post, and at the hand-out where the
      sender is asked again already
      ([ADR-0364](./0364-a-chat-turn-left-unanswered-is-answered-with-a-notice-turns-are-handed-out-in-commit-order-and-the-sender-is-rechecked-at-delivery.md)).
      The refusal is `bot.chat_manages`.
    - **A task** is asked where one is given, by every way one is, and
      again where the bot's tasks are listed or read. The refusal is
      `bot.task_manages`.
    - **A task's page is asked for whoever wrote it since.**
      `cowork_task_editors` keeps, for a page with an assignee, each
      principal who changed it and the last version they did, in the
      transaction of the change: its title, text, values and files, a
      move's note and a question's answer. `cowork_tasks` keeps the
      version last confirmed, by whom and when. Giving the task confirms
      the version it is given at. Where the bot lists or reads the task,
      everybody who changed it after that version is asked for as its
      giver is, but the bot itself. Another bot is never one who may,
      and neither is a writer with no name, on a public link.
    - **One who may not holds the task for that bot.** It is listed as
      held, with no text of it, and the page is refused `bot.task_held`
      on every route by which that bot reads or writes it, search and an
      export among them, since a page read otherwise is the same words.
      A person who may confirms it with `confirmCoworkTask`, naming the
      version they read, and is refused where the page moved since. The
      screen shows them what changed after the last one. Whoever gave it
      gets a notice of Cowork, and no bot is woken.
    - A task from before this table has no version confirmed and is held
      until one is. What is written is the version that was judged, so a
      change made meanwhile is not in it. What the bot had read before a
      change is what was confirmed, and it goes on with that.
    - A comment is material and holds nothing, and so is a page under
      the task's or linked from it.
    - **The first switch turned on** closes the conversations the bot
      has: turns not handed out are refused, and what is written next
      begins a conversation of a new identifier, for which the bot's
      process holds nothing. What was said stays readable to people.
      **It reaches an engine whose adapter keeps a home**, release 0.9.0
      of interface 2 and later: Claude Code, Codex and OpenCode there
      run every turn as a conversation of its own already (`HOME-2`). An
      adapter of before runs every turn in one conversation until its
      session ends, whatever garam calls it. The place reports which it
      is, with the stop's word. Where it is of before, or not reported,
      turning the first switch on says that what was said before stays
      in the bot's conversation until it is stopped and started, which
      ends the session.
    - Mail and the rest of Cowork are not asked. They reach the bot as
      material, and no route reads a grant or an approval from one.
12. **The exchange signs the actions of the switches for garam's own
    audience**: `iam:bot.create`, `iam:bot.configure`, `iam:bot.rename`,
    `iam:bot.switch`, `iam:bot.give`, `iam:bot.permit`,
    `iam:bot.delete`, `iam:bot.manage-stronger` and `iam:bot.read` join
    the list of ADR-0382 decision 2. The tool asks for the one its act
    needs. A token says what it is for and grants nothing: the row and
    the policy are read at the request, so a switch turned off is off
    for a token already signed. `iam:bot.place` is asked inside the
    operation and is in no token.
13. **What ends, ends as it does now.** A member who is suspended or
    leaves is no owner (ADR-0368 decision 5), so their bot is refused at
    the exchange and at the route. The rows stay while the bot does, and
    `getBotManageSwitches` answers beside each whether the owner's side
    permits it now. Turning a switch off, and deleting the bot that had
    it, change no other bot.
14. **The trash, built after the rest, is a stop and not a tombstone.**
    `deleteOrgBot`, and a person's deletion of a declared bot, stop it
    by decision 10 and write `trashed_at`. The same transaction empties
    what it holds: the tools, secrets, services and hosts of its
    declaration, its switches, and its rows in allow lists, role links,
    teams, projects, leads and page shares.
    - `trashed_at` is garam's own column beside the declaration, as the
      stop is, and while it stands every write of the declaration is
      refused `bot.trashed`, one of a client of before among them. So
      nothing taken out is put back, and the bot is not started, but by
      `restoreOrgBot`. Emptying it sets the mark of decision 5, so a
      write after it names a generation.
    - The declaration stays live, so its object, its name and its
      identifier are taken for the seven days, and the connector does
      not see a bot that is gone.
    - `restoreOrgBot` is a person's, on `iam:bot.delete`, and refuses a
      bot's token. It clears both marks and gives nothing back.
    - A sweep tombstones it after seven days. The connector then deletes
      the object, and its workspace with the volume by the evidence and
      grace it has for a bot that is gone (garam-bot-operator ADR-0099).
      Where a place keeps `/workspace` in no volume, a stopped Pod that
      is replaced loses it; `restoreOrgBot` answers whether the place
      reports a volume.
    - Until it is built, a deletion is a tombstone as now, and says so.

## Rejected alternatives

- **A chat from anyone, with the management tools held to the rights of
  who spoke in the turn.** garam knows who wrote each turn and not which
  turn a request belongs to: the exchange proves a bot, and the tool
  token is in the workspace, where a process may outlive the turn and
  its 30 seconds' lease. An automation's turn has no speaker and would
  have the most.
- **Working out what a role, a team or a share gives, to compare them.**
  It is the policy service's whole answer for every resource there is,
  and a mistake in it opens what this limit closes.
- **A lock only bots take.** A person could give the target a secret
  between a bot's check and its write.
- **A lock of its own, shared by people's writes and taken by
  triggers.** It was the first draft's. Declarations and pages take the
  organization's lock and then rows, so a trigger that waits for a
  second lock with those held, while a bot's act holds it and waits for
  the first, never ends.
- **Holding the lock over the policy service's write.** Chats and pages
  of the whole organization would wait on another service's answer, and
  a caller that died would let go of it with the write still on its way.
- **The stop and the trash in the declaration alone.** A client that
  writes a declaration whole, from before the words were there, takes
  them out without knowing.
- **Asking who may change a task's page at each change.** Typing in a
  page is a write each moment, and a right that is taken away later
  would go unread.
- **The switches over `iam:bot.place` with a condition on what
  changed.** The policy text would hold the switch's meaning, an access
  report would name one action for them all, and a person's permit of
  `iam:bot.place` would have to say it covers every kind.
- **A role for each switch and a role link for each row.** Roles are the
  ones a person and a bot may hold (ADR-0351), and seven more would
  appear wherever a role is chosen. The writer's rule of role links is
  taken (decision 6) without them.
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

- garam's `lib/grn` catalogue gains five actions before this repository
  can (`make -C policy check-gen` compares the two), and the manifest,
  the role table and the permission check follow.
- ADR-0368 rejected an action `iam:bot.switch` because it granted
  nothing that `iam:bot.register` did not. It does now: a bot may be
  given the one without the other. A permit an organization wrote for
  `iam:bot.register` stops switching bots, and is written again for
  `iam:bot.switch`; a forbid goes on working (decision 10).
- A guardrail an organization writes on any of these actions narrows
  every switch at once, and its access report names the permits.
- Changes to an organization's bots by bots, and every write of the list
  in decision 5, run one after another in one organization, with its
  chat posts and page moves. Each is short, and thirty an hour for a
  line bounds the bots'.
- A script that writes declarations without a generation stops working
  on a bot once a bot has changed it, and is told why.
- A member who edits the page of a manager bot's task stops the bot on
  that task until somebody confirms it.
- An organization that turns a switch on for a bot its members chat with
  ends those chats, and the tasks they give it, until it is off.
- A manager bot is refused any bot that is in a team or has a page
  shared with it, but for the page of a task it gave itself, unless its
  last switch is on.
- A bot's own memory, files and pages keep what others said before its
  first switch, and garam cannot sort them. The worktrees of its earlier
  tasks are among them.
- The bots of an operator, which have no declaration, are no target.

## Signs the decision was wrong

- A switch's row and its permit disagree for longer than a delivery.
- Organizations write guardrails on `iam:bot.place` for bots to narrow
  one switch, which would say the actions are cut wrong.
- `bot.target_holds_more` is most of what a manager bot is answered.
- Members ask why a bot stopped answering them, and the refusal does not
  tell them.
- `bot.busy` is answered often, which would say policies are written
  more than the count bears.
- People confirm held tasks without reading what changed.
