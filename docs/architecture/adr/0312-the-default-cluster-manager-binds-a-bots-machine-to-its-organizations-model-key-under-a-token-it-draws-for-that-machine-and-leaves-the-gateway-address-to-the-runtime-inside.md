# ADR 0312: The default-cluster manager binds a Bot's machine to its organization's model key under a token it draws for that machine, and leaves the gateway address to the runtime inside

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md);
> its Machine part superseded by [bot ADR 0095](../../../bot/docs/architecture/adr/0095-an-organizations-cluster-reaches-mvmd-through-one-agent-sandbox-provider-and-the-machine-resource-and-its-paths-go.md);
> its model-key path superseded by [garam ADR-0341](https://github.com/garamsh/garam/blob/4fdba72d8a1c2ee629bf6948d414949c9785b708/docs/architecture/adr/0341-an-organizations-model-routes-and-keys-are-registered-on-its-cluster-and-garam-knows-each-route-by-name-and-state-and-seals-no-key.md)
> Date: 2026-12-14

Drafted for #2701, the part of #2715 that
[ADR-0307](./0307-the-platform-seals-an-organizations-model-key-for-a-garam-run-clusters-gateway-and-the-default-cluster-connector-binds-each-bot-to-its-own-organizations-key.md)
left to the manager. It amends ADR-0307 decision 5 on two points.

## Context

- **What ADR-0307 decision 5 said.** The default-cluster connector
  writes `llm.garam.sh/binding` and `llm.garam.sh/env` on a Bot that
  uses a model key, and the manager binds the Bot's machine to the
  binding's secret under the per-Machine placeholder of
  `garamsh/mvmd#1026` and gives the engine the variables with the
  machine's gateway address and that placeholder put in.
- **What mvmd needs.** mvmd ADR 0111 item 3 puts the key in only where
  the secret's host is also on the Machine's `gatewayHosts`, and item 4
  makes the token the binding's placeholder, set by the caller at random
  for each Machine. The binding's name is the gateway's `<binding>` in
  `/llm/<binding>/`.
- **What the manager cannot know.** The machine's gateway address is
  hostd's, given to the guest in its own environment (the proxy
  variables) when the machine boots; the Machine API's spec carries no
  such address, so the manager has none to put in.
- **What a create compares.** The Machine API, and interface 3 after
  it, compares a create's spec with the machine's (LIFE-7). A token
  drawn again on every pass would make each pass a new spec.

## Decision

1. **The connector names the model API's host too.** Beside the two
   annotations, it writes `llm.garam.sh/host`, the `host:port` of the
   model API the harness calls, `api.anthropic.com:443` for
   `claude-code` and `api.openai.com:443` for `codex`: the one host the
   platform seals the key for. It is the connector's, as the other two
   are, and dropped where the declaration wrote it.
2. **The manager binds the machine and gives it the variables.** A Bot
   carrying the three annotations gets a machine whose
   `secretBindings` hold one binding, the token under the binding's
   name, whose `gatewayHosts` hold the host, and whose environment
   holds the env annotation's variables with `$(MACHINE_LLM_TOKEN)`
   replaced by the token. A Bot carrying some of the three, or an env
   that is not a JSON object of strings, is `Refused` with the
   annotation named, and no machine is made.
3. **The token is the machine's, drawn once.** It is `garam-llm-` and 64
   hex digits of 32 random bytes, drawn when the machine is first asked
   for and read back from the machine's binding of the same secret on
   every later pass, so the spec asked for stays the one the machine was
   made with. A machine bound to another secret than the Bot names is
   made again bound to the Bot's, under a new token: its workload is
   replaced where the provider can, and otherwise it is deleted and made
   again, as ADR-0311 does for a size.
4. **The runtime inside puts in the gateway address.**
   `$(MACHINE_GATEWAY)` is left in the variables, and the runtime in the
   machine puts in its gateway's address from the environment hostd gave
   it before it hands the variables to the engine. Building that is
   #2701's remaining part, with the engine taking a model base URL and
   token through interface 2 rather than the adapter's own environment
   (MODEL-1).

Rejected:

- **The manager reads the gateway address from the Machine API.** No
  read answers it, and adding one is mvmd's interface, which this
  decision does not need.
- **A host of the manager's configuration for each provider.** The
  connector already maps the harness to its provider and is where the
  platform's rules for a key are applied; one map keeps the host and
  the provider together.
- **A token derived from the Bot's UID and the binding.** It would need
  no read-back, but a token anyone who knows a Bot's UID could compute
  is not a token mvmd ADR 0111 item 4 means.

## Consequences

- A default-cluster machine of a Bot that uses a key holds no key, only
  its own token, and its gateway carries the model API's host.
- The token is in the machine's environment, which a read answers
  redacted; the binding's placeholder is read back, as every caller's
  is.
- Until the runtime inside puts in the gateway address and hands the
  variables to the engine, a bound machine's engine reaches no model.

## Signs the decision was wrong

- mvmd answers a Machine's bindings redacted, so the token cannot be
  read back and every pass makes the machine again.
- The model API's host in `gatewayHosts` must be written as the secret
  names it, without a port, for the gateway to put the key in.
- An organization's bot needs a second model API's host at once.
