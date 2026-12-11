# ADR 0227: A desktop secret is a keyring value with its sites, and a bot sends with it through the hub or is given it as an unprotected environment variable

> Status: accepted
> Date: 2026-12-11

Drafted for #2478. 0225 and 0226 are taken by #2505 and #2506 when
this is written, so this takes 0227.

## Context

- **What the owner decided.** The first release has a Secrets screen
  ([garam 첫 판 범위](https://github.com/orgs/garamsh/discussions/9#discussioncomment-20320829)).
  Without mvmd, a secret stays in the keyring and MCP servers and tools
  hold it and use it, so a bot never sees the value; a bot's code that
  must have the key gets it as an environment variable, and the screen
  shows that use as not protected (#2467, 2026-12-11). With mvmd, the hub hands the
  value to mvmd's gateway instead (#2485). Which bot may use which
  secret is the hub's permission check (#2343, D1).
- **What is built.** A connector's token is kept in the Secret Service
  keyring and nowhere else, and the hub calls the connector's server
  itself, so no token reaches a workspace
  ([ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 16). The bots given a connector are its `tool.call` grants,
  and a call needing one is refused with `needs-grant`, the owner asked
  ([ADR-0223](./0223-a-bot-lists-the-tools-of-each-connector-it-was-given-under-the-connectors-name-and-the-hub-checks-every-call.md)).
- **What a secret is for.** An API key that is not a connector's: a
  model provider's, a web service's. A bot uses it to call that
  service, which may be from a tool of the hub or from the bot's own
  code in its workspace.
- [ADR-0036](./0036-a-secret-in-garam-is-a-reference-not-a-value.md)
  keeps the value out of garam's store: garam holds where the value
  lives, and no surface serves it.

## Decision

1. **A secret is a name, its sites and its value, the value in the
   Secret Service keyring alone.** `hub.db` keeps the identifier, made
   from the name as a connector's is, the name and the sites; the
   keyring keeps the value under `secret/` and the identifier. No
   value is written to `hub.db`, a log, an error or what the page
   reads, and a computer where no keyring answers keeps no secret. The
   page sets a value and never reads one back.
2. **A site is a host, or `*.` and a domain for its subdomains, with a
   port where it is not 443.** It is where the hub may send the value,
   and nowhere else.
3. **The bots given a secret are its `secret.use` grants**, a fifth
   action of the permission check, decided as `tool.call` is: allowed
   where the owner gave it, `needs-grant` otherwise, the owner asked
   once. A secret removed, or added again under the identifier of one
   removed, closes the requests and takes back the grants left on it.
4. **A bot uses a secret through the hub's tool `send_with_secret`.**
   The bot writes `{{secret}}` where the value goes in an https URL, a
   header or the body. The hub checks the use as the bot the daemon
   names, sends the request only where its host and port are one of
   the secret's sites, puts the value in after the host is checked,
   follows no redirect, and answers the status, the headers and at most
   128 KiB of the body with the value cut out wherever the site echoed
   it. `list_secrets` lists the secrets by name with their sites and
   whether the bot is given each. The bot never sees the value.
5. **A bot whose code must have the value is given the secret with an
   environment variable's name.** The API lists that use with the
   variable and `protected: false`, so the page shows it as not
   protected; a use without one is protected. The same grant is
   checked for both. Putting the value in the bot's workspace is a
   change of `bot/`'s interfaces, #2507.

Rejected:

- **The value in `hub.db`, sealed.** It is
  [ADR-0036](./0036-a-secret-in-garam-is-a-reference-not-a-value.md)'s
  rejected store, and the keyring is the store the connectors already
  keep their tokens in.
- **A secret as a connector's token.** A connector is an MCP server; a
  secret is a key for any service, sent wherever its sites allow.
- **The value in a header the secret fixes,** such as
  `Authorization: Bearer`. Services take keys in different headers, in
  a query or in a body; a placeholder serves all of them, and is the
  shape mvmd's gateway swaps a fake value for (#2467).
- **The value given to the bot in a tool's answer** for the variable's
  use. It would be in the model's context and the bot's memory, not
  only in its code's environment.

## What it supersedes

| Decision | Now |
|---|---|
| [ADR-0036](./0036-a-secret-in-garam-is-a-reference-not-a-value.md), "No surface of garam's serves a secret's value" | **Holds** for the desktop's protected use: the hub sends the value to a secret's sites and serves it to no bot. **Narrowed** for the use by environment variable, which the owner chose for that bot and which the API marks not protected (decision 5) |

## Consequences

- A bot calls a service with a key it never sees, as long as the
  service is one of the secret's sites; a site that echoes the value in
  a form other than as given, or URL-escaped, reaches the bot with it.
- A request through the hub is one tool call: at most 128 KiB of an
  answer reaches the bot, and a redirect is answered, not followed.
- A secret the owner gives a bot by environment variable is not
  protected: the bot's code, and so the bot, can read it. Until #2507
  lands, such a use is recorded and checked but the value is not yet
  in the workspace.
- mvmd's gateway (#2485) can take the same sites and the same grants:
  the hub hands it the value, and the workspace sends the placeholder.

## Signs the decision was wrong

- Services the owners use need a value in a form the placeholder
  cannot be put in, such as a signature computed from it.
- Owners give most secrets by environment variable, so the protected
  path goes unused.
- A site echoes values often enough that bots read them back.
