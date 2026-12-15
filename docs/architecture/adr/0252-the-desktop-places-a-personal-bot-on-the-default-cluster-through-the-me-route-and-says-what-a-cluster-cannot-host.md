# ADR 0252: The desktop places a personal bot on the default cluster through the `/me` route, and says what a cluster cannot host

> Status: superseded by
> [ADR-0323](./0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md)
> Date: 2026-12-13

Drafted for #2772, part of #2766, #2502 and #2481. It builds on
[ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md),
which left the desktop's placement to this one, and on decision 3 of
the bot ownership decision
([#2481, comment 7653791180](https://github.com/garamsh/garam/issues/2481#issuecomment-7653791180)).
The number 0251 is #2501's, which its issues name; 0252 is the next
free one on `dev` and in the open pull requests.

## Context

- **What the desktop does today.** A bot of the app is a Bot declared on
  the PC's own hub, which runs it with the hub's tools, the secrets the
  PC keeps and the workspace kind the person chose. The account path
  has no client of declarations (ADR-0202 decision 3 keeps it apart
  from the hub's).
- **What the platform offers.** `/me/default-cluster/declarations`
  places a Bot object on the signed-in person's own instance, which
  must name the namespace `user-<id>` (ADR-0250 decisions 3 and 4).
- **What a cluster cannot host.** The default cluster runs a bot's
  process in a container of its own (ADR-0246). It has none of the PC's
  hub, its tool servers, its secrets, its place's services, the harness
  accounts signed in on the PC, or the PC's workspace classes.

## Decision

1. **Placing is the person's action on a bot's screen.** The bot's
   screen has a tab, Where it lives, that says the bot is on this PC and,
   once placed, that it is also on the default cluster, isolated. It
   places the bot, writes it again as its next generation when the
   person sends the settings once more, and takes it off. Nothing is
   placed without the person's action, and nothing is moved: the bot of
   this PC stays as it is, with its memory, mail and files.
2. **The core writes the object, and the page names a bot.** The core
   reads the bot from the PC's hub, writes the Bot object the cluster
   takes, names the person's namespace from the session's identity with
   `grn.NamespaceOf`, and sends it through the account client. The two
   paths of ADR-0202 stay apart: the hub's client and the account's
   client share no code, and the object is the only thing that passes
   between them, in one service of the app.
3. **The object carries who the bot is and nothing of the PC.** It
   keeps the persona, the agent (harness, model, worker model) and the
   hosts the bot may reach. It leaves out the hub's tools entry, other
   tools served from the PC, secrets, services, harness accounts and the
   home workspace's class and file lifetime, which the cluster decides.
4. **What is left out is said.** The core answers the parts it left
   out, and the screen lists them in words after a placement, in both
   languages. A bot is never placed with a part dropped unsaid.
5. **A declaration is found by the bot's name.** The core keeps no
   record of placements: it lists the person's declarations and finds
   the Bot of that name, and writes over it or deletes it. The cluster's
   own list is the one source of where a bot lives. The screen words a
   placed bot as declared on the cluster, not as running there, which
   the cluster's runner decides.

## Not decided here

- **A person's own registered cluster.** #2771.
- **Keeping a placed copy equal to the bot of this PC.** A change of the
  bot's settings reaches the cluster only when the person sends it
  again; making that automatic is a later decision.
- **What a placed bot may do on the cluster.** The cluster's own
  policy for a person's bots follows ADR-0250 and ADR-0248, which this
  decision does not change.

## Consequences

- A signed-out person sees the tab and is asked to sign in; nothing is
  sent.
- A refusal of the platform (the plan's cap, a namespace the connector
  refuses, an invalid object) reaches the screen as the platform words
  it, and the bot stays on this PC as it was.
- A bot that is no longer on this PC but is still declared on the
  cluster is listed under the bots, as "Still on the default cluster",
  with a button that takes it off, so no placement is left that the
  person cannot reach.
- A list and then a write is not one step on the platform, so two windows
  placing the same bot at once could leave two declarations of its name.
  Every placement ends by settling the name: the declaration with the
  least identifier is the bot's, the others are deleted, so any two
  writers reach the same one; a take-off deletes every declaration of the
  name. A refused write leaves the placement as it was.
