# ADR 0203: The agent-to-bot rename rewrites stored GRNs and keeps old names only where another repository reads them

> Status: accepted; decision 5 superseded by
> [ADR-0330](./0330-the-machine-api-and-the-chart-setting-say-bot-with-no-alias.md)
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2156, step 1 of #2091. The number is reserved on #2156.
garam is read at
`26c62e1b008ff287f9c6d628a607a4a972774c0f`; a claim below holds for it.

## Context

- **ADR-0179 left the code, schema, API and GRNs to a later
  migration.** It says a `grn:<org>/iam/agent/<id>` issued before the
  migration identifies a bot after it. #2091 says an old GRN is refused,
  not aliased. For a stored record the two meet only if the record is
  rewritten.
- **There is one identifier space already.** A declared bot is
  `grn:<org>/iam/bot/<id>`, and a declaration whose identifier an agent
  holds is refused (`bot.ErrDeclarationIDHeldByAgent`). The other
  direction is not checked.
- **Stored names.** The platform's tables, GRN columns in message,
  watch, audit and credential tables, and a check on the type segment
  (`agents_grn_ownership`) hold `agent`. The policy service's entity
  store and every stored policy text name `Iam::Agent` and
  `iam:agent.*`.
- **`iam:bot.read` exists** and decides reading a bot's availability
  (ADR-0197).
- **Other repositories read the machine API**, its token prefixes and
  the `Garam-Execution` header: the Operator and the supervisor.
- **garam is pre-release.** The records of the running environment,
  aurora, are the ones a migration has to carry.

## Decision

1. **Stored names are rewritten, not aliased.** One step (#2158)
   rewrites every `grn:<org>/iam/agent/<id>` to
   `grn:<org>/iam/bot/<id>`: the platform's tables, the GRN columns of
   its message, watch, audit and credential tables and the check on the
   type segment, by a platform migration; and the policy service's
   entity store and every stored policy text (`Iam::Agent` to
   `Iam::Bot`), by a policy service migration. After it an
   `iam/agent` GRN is refused. ADR-0179's "identifies a bot after
   migration" holds by this rewrite: the record the old name named is a
   bot, under its new name.
2. **Actions are renamed with no alias.** `iam:agent.*` becomes
   `iam:bot.*` and `iam:agent-template.*` becomes
   `iam:bot-template.*`. `iam:agent.read` merges into the existing
   `iam:bot.read`, so a stored grant or forbid of either then covers
   both reading a bot and reading its availability.
3. **The policy service learns the names first and rewrites later.**
   #2157 adds the `bot` names beside the `agent` ones and moves no
   data. #2158 rewrites the stored data in the release that switches
   the platform, with the policy service upgraded in that release.
   Between the two upgrades a decision that meets one old and one new
   side is refused; the rollout fails closed.
4. **One resource, one package.** `platform/internal/agent` merges into
   `platform/internal/bot`. An identifier names one bot: the rewrite
   refuses to run over an identifier an agent record and a declaration
   both hold in one organization, and after it creating either under an
   identifier the other holds is refused.
5. **Deprecated aliases are kept only where another repository or an
   operator's configuration still says the old name.**

   | Old name | Ends when |
   |----------|-----------|
   | machine API `/agents/…` routes | the garam-bot release whose Operator and supervisor read the bot routes is deployed on aurora; #2165 removes them |
   | machine API `/agent-enrollments` and `/agent-enrollment-approvals` routes | the same event |
   | machine API `/operators/{controller}/managed-agents` | the same event |
   | `GARAM_AGENT_TOKEN_LIFETIME` and `machine.agentTokenLifetime` | the next chart minor after the one #2161 ships in |

   The browser API, the SDKs and the CLI get no alias: garam's own
   console and CLI change in the pull request that renames what they
   call. Policy actions get none: stored text is rewritten.
6. **The token prefixes `garam_at_` and `garam_st_` and the
   `Garam-Execution` header do not change.** They are opaque wire
   values, and changing them invalidates live tokens for no gain.
7. **The issues under #2091 run in this order:** #2157, #2158, #2159,
   #2160, #2161; then #2162, #2163 and #2164 in parallel, their paths
   disjoint; #2165 last.

## Rejected alternatives

- **Accepting both GRN forms.** Every comparison, key and signature
  check would have to know that two strings name one record, for a
  system with no release to stay compatible with.
- **Refusing old GRNs without a rewrite.** The records aurora holds
  would stop naming anything, against ADR-0179.
- **Rewriting the policy service's data in #2157.** The platform would
  still send `agent` names, so the policy service would have to
  translate every input and answer until #2158.
- **Two packages.** One resource would have two domains to agree.
- **New token prefixes and header name.** See decision 6.

## Consequences

- A stored name in the five-segment form of ADR-0001 stays as ADR-0142
  left it; the rewrite reaches `iam/agent` names only.
- A consumer holding an `iam/agent` GRN, or sending or reading an
  `iam:agent.*` action name, stops matching at #2158. The route aliases
  of decision 5 keep paths, not names.
- The rewrite changes text in `policy_versions` and in audit records,
  which are otherwise never rewritten. This once, the rename is the
  reason.

## Errata

- 2026-12-05 — Decision 5 names the routes the machine API aliases, but
  not the body field names those routes carry, and decision 6 names
  the opaque wire values that stay, but not the
  `agent-enrollment.v1` contract string. Neither was settled when
  written; #2158 settles both without changing a decision. A machine
  API body field changes its name with the route the step renaming it
  moves (#2159, #2160, #2161), and an `/agents…` alias route of
  decision 5 keeps the old field names, since the caller it exists for
  reads them. `agent-enrollment.v1` stays, as the token prefixes do:
  it is an opaque wire value under decision 6. The migrations of
  decision 1 are one-way: neither carries a down file, as 000095 has
  none, since an `agent` name is what the rewrite exists to end.
