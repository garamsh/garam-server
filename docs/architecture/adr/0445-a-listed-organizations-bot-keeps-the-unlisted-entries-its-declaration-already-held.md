# ADR 0445: A listed organization's bot keeps the unlisted entries its declaration already held

> Status: accepted
> Date: 2026-12-27

It supersedes
[ADR-0431](./0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md)
in part: in decision 4, the one sentence that refuses a declaration of a
`listed` organization's bot that names a server on an unlisted host.
Everything else of that decision stands.

## Context

The setting can change after a bot is declared, so a stored declaration
can name a server the organization no longer lists. A client writes the
whole declaration, so refusing every write that names such a server
refuses any change of that bot: taking one of two such entries out, or
changing its model. What a connector is handed leaves such an entry out
whatever is stored.

## Decision

A declaration of a `listed` organization's bot is refused 400, naming
the host, where a tool or service that is new, or whose name, `server`
or federated `tokenURL` changed, is on a host that is not listed. An
entry is compared with those of the declaration the write replaces, read
in the write's own transaction. A new bot holds none.

## Consequences

- A bot holding unlisted entries can be changed, and each of them taken
  out or left.
- What a bot reaches does not widen: the object handed out still leaves
  every unlisted entry out.
- A stored declaration may name a server its bot does not reach, and
  `open` hands it out again.
- An entry taken out and put back is a new one, and is refused.

## Signs the decision was wrong

- People take a stored unlisted entry for one the bot can use.
