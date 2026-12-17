# ADR 0223: A bot lists the tools of each connector it was given under the connector's name, and the hub checks every call

> Status: accepted
> Date: 2026-12-11

Drafted for #2386, which reserves no number: 0223 is the next free one
on `dev` and in the open pull requests.

## Context

- **What is built.** The hub keeps the owner's connectors, each a
  remote MCP server whose token is in the keyring, and the bots given a
  connector are the `tool.call` grants on its identifier (#2415). The
  hub serves each bot its own tools on one `hub` entry of interface 12
  release 0.6.0, with one list for every bot (#2409, #2416).
  [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 12 makes a `tool.call` of a connector `allow` where the
  owner gave the bot that connector and `needs-grant` otherwise, the
  latter refused at once with the reason, the owner asked; decision 16
  has the hub call the server, so no token reaches the daemon or a
  workspace.
- **What interface 12 takes.** A client puts one list on each Bot's
  entry: at most 128 tools, each named by `^[A-Za-z0-9_-]{1,128}$`
  once, each schema an object of type `object`, the body at most
  1 MiB (TOOLS-1, T-7). The daemon answers a call of a tool absent
  from the list as an unknown tool, so it never reaches the hub
  (CALL-10), and a client takes a call within 5 seconds or it ends
  (CALL-6).
- **What a connector's server is.** Listing its tools is a request
  over the network that may take up to a minute (#2415), and its
  tools' names and schemas are the server's.

## Decision

1. **A bot's list is the hub's own tools, then the tools of each
   connector it is given, in identifier order, on the one `hub`
   entry.** A connector's tool is named its identifier, `__` and the
   tool's own name, and described as that connector's. An identifier
   holds no `_`, so the first `__` ends it: two connectors' tools, or a
   connector's and the hub's, never share a name.
2. **Every call of a connector's tool is checked when it is made.** The
   bot is the one the daemon names, never an argument; the arguments
   go to the server as the bot gave them. The hub refuses a connector
   it no longer holds without asking the owner, then asks `Check` with
   the connector as resource through the one function that records a
   grant request, and calls the server only on `allow`.
3. **A bot asks for a connector it is not given with a tool,**
   `ask_for_connector`, since the daemon refuses a tool that is not in
   its list. It runs decision 2's check: a bot given the connector is
   told so, and any other is refused with `needs-grant`, the owner
   asked once. `list_connectors` lists every connector and whether the
   bot is given it.
4. **The lists follow the grants.** The hub puts every bot's list at
   start, every minute, and within 2 seconds of a change in which
   connectors a bot is given. It lists each given connector's tools
   from its server beside the calls, never in their way, so a slow
   server delays no call.
5. **A list is cut to what interface 12 takes,** keeping tools in order
   up to 128 and 1 MiB and leaving out each tool whose name or schema
   TOOLS-1 refuses; the hub's own tools come first and are never cut.
   A connector whose server cannot be listed adds no tools until it
   can. Each is reported in the app's log, which names the bot or the
   connector and never a token.

Rejected:

- **An entry for each connector.** A Bot's entries are its
  declaration, which the app writes; giving and taking back a
  connector would rewrite and restart the Bot, and a name could
  collide with the hub's.
- **Every connector's tools in every bot's list, refused by the
  check.** A bot would read the tools of services the owner did not
  give it, and its model would call them only to be refused.
- **One generic tool that calls any connector's tool by name.** Its
  schema could not describe the arguments of the tool it calls, so the
  model would call blind.

## Consequences

- A harness may read its list once, when its task starts. A task
  started before a grant lists the connector from the next task, and
  one started before a taking back still lists it: its call is refused
  by decision 2, and, as ADR-0219 decision 12 has it, the owner is
  asked again.
- A connector's server that echoes its own token in an answer reaches
  the bot with it: the hub passes the answer on as it is, as it passes
  on everything else the server says.
- The hub reads which connectors each bot is given every 2 seconds
  while the app runs, from its own database.

## Signs the decision was wrong

- Bots are given more tools than a list holds, so tools are cut.
- Owners take a connector back and are asked for it again by a task
  that still lists it.
- Servers name tools that TOOLS-1 refuses, so they never reach a bot.
