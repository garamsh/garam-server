# ADR 0247: The default cluster runs on plan settings, keeps the home IP and the hosts clean, and holds an organization's AI key sealed for its gateway

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md) and
> [ADR-0326](./0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md);
> amended in part by bot ADR 0077 (the screen does not say "not protected": a secret is marked by where it lives, "kept outside the bot", "inside the isolated bot" or "on this PC as it is") and ADR-0314 (path 1: a model key names 1 to 64 allowed models, as mvmd's LLM gateway requires)
> amended by [ADR-0250](./0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md)
> (the plan table also gives a person's own instance its plan)
> Date: 2026-12-12

Drafted for #2502, #2595 and #2715. The owner approved the number
0247.

Append-only: once merged, the body below is not rewritten. It
supersedes [ADR-0246](./0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md)
in part, as its decisions say.

## Context

- **What the owner decided after ADR-0246.** In the decision comments
  of 2026-12-12 on #2502, #2595 and #2715 the owner opened the default
  cluster on the home cluster (aurora) to every organization, put
  home-IP protection and node separation in the first release, set
  plans and limits as settings, and changed how an organization's AI
  key is kept. Machine sizes and the cluster cap were then set from
  the capacity of the mvmd hosts: three Proxmox VMs of 4 vCPU and 5 to
  7 GB each, about 12 vCPU and 18 GB together.
- **What ADR-0246 says that this changes.** Decision 8 says garam
  holds no key of the organization's. Decision 5 sets the quota at "the
  organization's cap of concurrent bots" without saying where the cap
  comes from, and says nothing of a cap on the cluster. Decision 6
  denies destinations and says nothing of a machine's rate, its ports
  or its record. It says nothing of where the mvmd hosts run.
- **What mvmd and aurora settled.** The gateway's interface is
  `garamsh/mvmd#1026`, the per-machine egress limits are
  `garamsh/mvmd#1027`, and the site's backstop is `garamsh/aurora#1104`.

## Decision

1. **Plans and limits are settings, and no number is in code.** A plan
   gives an organization a cap of concurrent bots, a month's run time,
   a machine size and a disk for each bot, and a limit of the whole
   cluster applies beside them. The first defaults are:

   | | Free | Pro | Team |
   |---|---|---|---|
   | concurrent bots | 1 | 3 | 10 |
   | run time a month, the organization's total | 20 hours | 100 hours | 400 hours |
   | machine | 1 vCPU, 2 GB | 1 vCPU, 2 GB | up to 2 vCPU, 4 GB |
   | disk for each bot | 10 GB | 20 GB | 20 GB |

   The cap of the whole cluster is 6 machines at once, 2 for each host,
   which leaves each host its own share, and memory is not
   overcommitted. All of these rise with the hosts. A bot that would
   pass the cluster's cap waits in a queue and the page shows that it
   waits. A bot that reaches its organization's limit is stopped and
   shown as "limit reached" (the UI's Korean label is its own string),
   since the first release has no billing.
   Until billing exists the operator gives an organization Pro or Team,
   and `garam bot-usage limit` widens to a plan. The price column of
   the comparison is shown as "coming soon" (likewise). Time counts
   as ADR-0237 says, and a machine idle for 10 minutes is put to
   sleep and not counted while it sleeps. Plan limits are run time,
   concurrent bots and disk only; model use is never counted in them,
   since the AI key is the organization's own. This replaces the cap's
   unstated source in ADR-0246 decision 5: its `ResourceQuota` holds
   the organization's plan cap, and its storage cap is still that cap
   times the machine disk.
2. **Each machine's egress is limited to keep the home IP clean.** A
   bot's traffic leaves through the home public IP, so mvmd's
   `mvm-hostd` holds, for each machine (`garamsh/mvmd#1027`): TCP ports
   25, 465 and 587 out are dropped and counted, with no setting to open
   them; egress is 20 Mbit/s by default and shaped, not stopped;
   outbound connections at once are 256 by default; each finished
   outbound connection is one structured line in the host's journal
   (machine, caller, destination, start, duration, bytes each way),
   with no payload and not collected across the cluster. A host flag
   and the Machine spec change the two numbers. A machine that keeps
   passing the connection cap or tries the mail ports too often in a
   window is stopped by its host, and mvmd's orchestrator records
   `machine.stopped` with reason `egress-limit`. garam reads that event,
   records the reason and tells the organization's administrators
   (#2727). The site's backstop is `garamsh/aurora#1104`: the Proxmox
   VM firewall blocks the mail ports out of the hosts and caps each
   host's total bandwidth. This adds to ADR-0246 decision 6, whose
   denied ranges stand.
3. **The mvmd hosts run none of our services.** The three hosts are
   Proxmox VMs, not Kubernetes nodes, and carry no OpenBao, database or
   other garam service, since a user's bot and the gateway run on them.
   The first release separates them by firewall.
4. **An organization's secrets are sealed by garam for its cluster's
   gateway, and garam can never open them; a bot uses them by one of
   three paths.** This replaces ADR-0246 decision 8's "garam holds
   none". The organization enters a secret in garam's secrets screen,
   with the cluster it is for. garam seals it at once with the public
   key of that cluster's gateway and stores the sealed value and the
   organization, never the secret. After sealing, garam holds nothing
   that opens it. The screen shows it never again; it is replaced or
   deleted. It separates model keys from HTTP secrets and from other
   secrets. The first release takes API keys only for a model;
   whether a subscription login may run on our servers waits for the
   provider's terms.
   - **The gateway's key.** The default cluster's gateway private key
     is kept in OpenBao; a user cluster's is inside that cluster only.
     OpenBao runs off the hosts (decision 3), so the gateway gets the
     key from there as mvmd specifies and holds it in memory on its
     host. garam reads the public keys from the Machine API,
     `GET /machines/v1alpha1/gateway-keys`, as `[{id, publicKey,
     algorithm}]` over the mTLS caller connection and the orchestrator's
     CA already in use. `id` is the SHA-256 of the public key. garam
     is configured with the key id it trusts for each cluster and
     refuses another. To rotate, the operator adds a key, both are
     listed, garam seals again to the new one, and the old one goes.
   - **The format.** HPKE base mode (RFC 9180) with DHKEM(X25519,
     HKDF-SHA256), HKDF-SHA256 and ChaCha20-Poly1305, by Go's
     `crypto/hpke`. The sealed value is the base64 of the encapsulated
     key joined to the ciphertext. The info and AAD bind a fixed label,
     the caller's name, the secret's name and the sorted allowed
     addresses; their exact bytes are in mvmd's ADR for #1026 and are
     not restated here.
   - **The hand-over.** garam sends it through mvmd's caller-owned
     secrets API (`garamsh/mvmd#933`, its ADR 0081) as `sealed`, `keyId`
     and `allowedHosts`, and a machine binds it by name. A plaintext
     value is refused 422. A new sealed value put in place reaches a
     running machine on the next cycle with no restart. Without a
     gateway the machine stays pending with its reason.
   - **Path 1: a model API key goes through the LLM gateway.** The
     LLM gateway runs inside `mvm-egress` on the host that opens the
     seal (`garamsh/mvmd#1029`); on garam's server it would need garam
     to open the key, which the seal exists to prevent. The engine's
     base URL is set to `http://<machine gateway>:8090/llm/<binding>/`
     (`ANTHROPIC_BASE_URL` for Claude Code), where `<binding>` is the
     sealed secret's binding name, and its API key is the per-Machine
     placeholder token from #1026. The real key never enters the
     machine. The sealed secret carries an `llm` field, `{provider,
     allowedModels, limits}`, which garam sends with the key. The
     gateway adds the real key, counts use for each bot, and keeps the
     limits and the allowed models it was given. Use arrives as the
     machine events `machine.llm-usage` and `machine.llm-limit`, which
     garam records for each bot and shows to the organization. When
     garam creates a bot on the default cluster it gives the engine
     that address and token. `allowedModels` and `limits` are optional
     values the organization sets on its own bot. Model use is never
     counted in plan limits, since the key is the organization's own.
   - **Path 2: an HTTP secret is put in by egress substitution.**
     `mvm-egress` opens it only for a request to an address in
     `allowedHosts` and puts it into that request; the machine holds a
     dummy value. It records each use (machine, secret name, host,
     time, never the value) and the orchestrator shows it as a machine
     event.
   - **Path 3: a secret that is not HTTP stays in the bot.** A database
     password or an SSH key cannot be put in by a request, so it is
     inside the bot and the screen marks it "not protected". This is
     the only path that is not protected. How such a secret reaches
     the machine without garam opening it is not in mvmd's interface
     yet ([#1026](https://github.com/garamsh/mvmd/issues/1026) and
     [#1029](https://github.com/garamsh/mvmd/issues/1029) do not
     cover it); it is an open interface that mvmd's lead specifies, and
     this ADR does not guess it. There is no fallback that puts a model
     key or an HTTP secret in the machine, since garam cannot open one.
   - **Where the risk stays.** A compromised garam server can read a
     secret while it is entered and before it is sealed, and a
     compromised gateway host exposes the keys of that cluster, held in
     its memory there, which is why decision 3 keeps our services off
     the hosts. The owner accepts both for the first release. The
     browser does not encrypt the secret itself, since the code that
     would do it is code the server sends.
   - **The organization's part.** Changing a key applies to running bots
     at once. The use record says which bot used it and when. The screen
     tells the organization to make a key for garam alone and to set the
     provider's spending limit. An organization may instead point at a
     secret inside its own cluster, which exists already.

This supersedes ADR-0246 decision 8, and decision 5 and decision 6 in
part as decisions 1 and 2 say. ADR-0246's other decisions stand.

## Consequences

- garam holds a sealed key for each organization that entered one, and
  no way to open it; a leak of garam's database leaks no key.
- garam trusts a gateway key by id for each cluster, so a rotation is
  a configured change and not a discovery.
- The default cluster refuses by plan and by the cluster's cap, and the
  limits change by setting; raising a number is no release.
- With the cap at 6 machines, a seventh bot waits, and a Team's
  concurrency of 10 is never reached until the hosts grow.
- A machine that abuses the home IP is stopped by its host before garam
  knows, and garam learns it from the event; a late reader costs
  a late notice only.
- A bot on the default cluster has no engine key until #2715 builds
  decision 4 and `garamsh/mvmd#1026` and `garamsh/mvmd#1029` have
  merged.
- Three mvmd interfaces are open, and decision 4 states them as they
  are proposed: the gateway keys, the sealed format and the secrets
  fields in [#1026](https://github.com/garamsh/mvmd/issues/1026); the
  `llm` field, the base URL and the usage events in
  [#1029](https://github.com/garamsh/mvmd/issues/1029); and how a
  non-HTTP secret reaches a machine, which no mvmd issue covers. A
  different interface in mvmd's ADR amends this ADR by a new one.
- A non-HTTP secret is inside the bot and is shown as not protected.

## Signs the decision was wrong

- Memory on a host runs short with fewer than 6 machines, so the sizes
  of decision 1 were too large for the hosts.
- The home IP is listed by a mail or abuse service though the mail
  ports are dropped, so decision 2's limits were too loose.
- An organization's key reaches a machine of another organization, a
  model outside `allowedModels` or an address it was not allowed, so
  the binding of decision 4 failed.
- A model key is found in a machine, so path 1 was bypassed.
- Organizations ask to enter a key that garam can read to test it, so
  the sealed form cost more than it protects.
