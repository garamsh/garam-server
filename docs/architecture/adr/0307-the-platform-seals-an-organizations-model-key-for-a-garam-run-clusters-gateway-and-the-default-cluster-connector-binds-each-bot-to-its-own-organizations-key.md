# ADR 0307: The platform seals an organization's model key for a garam-run cluster's gateway, and the default-cluster connector binds each bot to its own organization's key

> Status: accepted;
> its model-key path superseded by [garam ADR-0341](https://github.com/garamsh/garam/blob/cb21efc80b6db2a577f66acf32b2400e9c084c89/docs/architecture/adr/0341-an-organizations-model-routes-and-keys-are-registered-on-its-cluster-and-garam-knows-each-route-by-name-and-state-and-seals-no-key.md)
> Date: 2026-12-14

Drafted for #2715, which reserved 0307. It builds the model-key path of
[ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
decision 4 on garam's side and decides the three things that decision
left to the builder: who holds the cluster's caller credential, what a
secret is named in a Machine API every organization shares, and how a
bot names the key it uses.

## Context

- **What ADR-0247 decided.** garam seals an organization's key with the
  public key of its cluster's gateway, trusts one key id for each
  cluster, sends the sealed value through mvmd's caller-owned secrets
  API with an `llm` field `{provider, allowedModels, limits}`, and gives
  the engine of a bot on the default cluster the LLM gateway's base URL
  `http://<machine gateway>:8090/llm/<binding>/` and the per-Machine
  placeholder token as its key.
- **What garam already had.** The desktop seals each HTTP secret to its
  PC's gateway key with `machineapi.SealSecret` (ADR-0297) and calls the
  Machine API as the caller its setup gave it. The platform called no
  Machine API. The default cluster's connector applies each
  organization's declarations in `org-<id>` (ADR-0246, #2723), and the
  manager's Workspace controller makes the machine of each Bot.
- **What mvmd built.** `garamsh/mvmd#1029` merged as mvmd ADR 0111
  (Machine API spec release 11): a secret of `provider: llm` holds a
  model API's key with `llm: {provider, allowedModels, limits}`, names
  exactly one host, and is sealed with the `llm` field bound into the
  seal beside every other field but the value (mvmd ADR 0104 item 5).
  `allowedModels` holds 1 to 64 names of visible ASCII with no quote or
  backslash; a request for any other model, or naming none, is
  refused. A limit absent or 0 is none. The key goes in only at the
  gateway's LLM listener, port 8090, for a request carrying the
  binding's placeholder from its Machine. A Bot names the place's AI
  accounts it uses in `agent.accounts`, and says it reaches its model
  by a key with `agent.auth: apiKey`.

## Decision

1. **`serve api` calls each garam-run cluster's Machine API as garam's
   caller.** The file `GARAM_MODEL_KEY_CLUSTERS_FILE` lists the
   clusters, each with its Machine API's address, the CA its certificate
   chains to, garam's caller certificate and key, and the one gateway
   key id garam trusts for it. The cluster every default-cluster
   instance runs on is named `default`. The caller's common name is the
   one the seal binds. The chart mounts the file and the certificates
   from the Secret `api.modelKeys.secretName`; without the file the
   routes answer 503 and no Bot is checked against a key.
2. **A key is sealed to the trusted key alone.** `PUT
   /orgs/{org}/model-keys/{name}` reads `GET .../gateway-keys`, takes
   the key whose id is the configured one only where its id is the
   SHA-256 of its bytes and its algorithm the seal's, refuses any other
   (`model_key.gateway_key`, 409), seals with `machineapi.SealSecret`
   for the provider's one host with `provider: llm` and the `llm` field
   whole before it is sealed, checks the request as the Machine API
   does, and puts it in the Machine API. A key allows 1 to 64 named
   models; its limits are sent only where one is set. A change of the
   models or the limits is a new seal, so it is a PUT with the value
   again. Only then is the row written in `model_keys` (migration
   000136): the sealed value, the key id, the
   binding, the provider, the allowed models and the limits, never the
   key. No answer carries the value or the sealed value. A PUT of the
   same name replaces it; `DELETE` takes the secret out of the Machine
   API first and then the row. Writing is `iam:org.update`, listing
   `iam:org.read`.
3. **A key's secret is named by its organization and its name.** Every
   organization's secrets live under one caller, so the secret, and the
   gateway's `<binding>`, is `mk-` and 40 hex digits of the SHA-256 of
   the canonical owner and the key's name (`grn.ModelKeyBinding`). One
   organization's name never names another's secret, and since the seal
   binds the name, a value sealed for one binding opens under no other.
4. **A bot uses a key by naming it as its account.** A Bot with
   `agent.auth: apiKey` names the organization's model keys in
   `agent.accounts`; the first is the one its engine is bound to. The
   platform refuses a declaration on the default-cluster instance
   (`model_key.bot`, 400) that names an account its organization holds
   no key of for the default cluster, a first key of another model API
   than its harness calls (`claude-code` calls `anthropic`, `codex`
   `openai`, and no other harness takes a key through the gateway), no
   model, or a model or a worker model the first key does not allow. The
   gateway keeps the allowed models too.
5. **The connector binds the bot, and the manager puts in what only the
   machine knows.** Applying a Bot that uses a key, the default-cluster
   connector writes the annotation `llm.garam.sh/binding`, the binding
   read off the instance's organization and never off the declaration,
   and `llm.garam.sh/env`, the engine's variables as JSON:
   `ANTHROPIC_BASE_URL` and `ANTHROPIC_API_KEY` for `claude-code`,
   `OPENAI_BASE_URL` and `OPENAI_API_KEY` for `codex`, the URL being
   `http://$(MACHINE_GATEWAY):8090/llm/<binding>/` and the key
   `$(MACHINE_LLM_TOKEN)`. Any `llm.garam.sh/` annotation the
   declaration wrote is dropped, and a Bot of another harness that uses
   a key is refused. The manager that makes the machine binds it to the
   binding's secret under the per-Machine placeholder of
   `garamsh/mvmd#1026` and gives the engine those variables with the
   machine's gateway address and that placeholder put in.
6. **No key is in a declaration, a log or a report.** The value goes
   from the request to the seal; a refusal quotes what the Machine API
   said, which never quotes a value; the declaration and the Bot carry
   the binding and the variable names alone.

Rejected:

- **Having the connector or the manager put the secret.** Either holds a
  Machine API credential already, but the key would then cross garam in
  a declaration or a second store before it is sealed; sealing where it
  is entered keeps it in one request.
- **Naming the secret by the organization's identifier and the key's
  name.** It reads better, but an organization identifier and a name
  together can exceed a DNS label, and a digest keeps one rule for an
  organization and a person.
- **A field of its own on the Bot for the key.** It would change
  interface 1; `agent.accounts` already names the accounts a harness
  may use, and a model key is one.

## Consequences

- garam's database holds sealed keys and nothing that opens them; the
  platform's caller certificate can put and delete secrets of every
  organization in the cluster, which is the same reach the manager's
  credential has (ADR-0246 decision 5).
- Until the manager reads the two annotations (#2701), a bound bot has
  no engine key on the default cluster.
- Deleting an organization drops its rows and leaves its secrets in the
  Machine API, which no machine binds once its bots are gone.
- The CLI writes a key with `garam api model-keys put <name> --body
  @key.json`, so the key stays out of the shell's history.

## Signs the decision was wrong

- mvmd names the LLM gateway's `<binding>` other than by the caller's
  secret, so the connector's URL reaches no key.
- The manager needs the placeholder before the machine exists, so the
  variables cannot wait for the machine's own values.
- Organizations need more than one key at once for a bot, which the one
  bound account cannot carry.
