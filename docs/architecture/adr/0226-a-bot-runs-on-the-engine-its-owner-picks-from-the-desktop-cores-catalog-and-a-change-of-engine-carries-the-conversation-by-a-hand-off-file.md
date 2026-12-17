# ADR 0226: A bot runs on the engine its owner picks from the desktop core's catalog, and a change of engine carries the conversation by a hand-off file

> Status: accepted
> Date: 2026-12-11

Drafted for #2476, which reserves no number: 0224 is #2471's, so 0225
is the next free one on `dev` and in the open pull requests.

## Context

- **What the owner decided.** The first release supports several
  engines, the well-known ones: Claude Code, Codex, opencode, Gravity
  and pi, and each bot has its own (discussions #9, "garam 첫 판 범위",
  2026-12-12, item 5). Gravity is Google Antigravity (discussions #9,
  "비용·결제·로그인·호스팅", item 5). AI costs are the user's: a bot
  uses the account or key its owner connected (same comment, item 1).
- **What the hub assumed.** It declared every bot on `claude-code`
  with `api.anthropic.com` as its one host, and kept no engine with a
  participant
  ([ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 6, the record table).
- **What a Bot already names.** Interface 1 names a bot's engine as
  `spec.agent.harness`, a lowercase name of at most 63 characters, such
  as `claude-code` or `codex`. The place's host sandbox runs a
  harness's program as it finds it on the host (ADR-0220). The daemon
  runs only `claude-code` today; running the others is #2477.
- **What carries a conversation.** A harness keeps a bot's
  conversation in its own session: Claude Code's adapter resumes one
  session from task to task. Engines do not share a session's record:
  its format, tool names and calls differ, a Claude thinking block is
  signed and no other model takes it, and a tool's output may carry an
  instruction or a secret. The owner decided that each chat keeps an
  engine-neutral Markdown hand-off, written at a compaction, a change
  of engine and a session's end, and read by the engine that starts
  without the conversation (#2324, decision of 2026-12-11).
- **What was found of the engines** (checked 2026-12-11):
  - Google Antigravity has a command-line agent, `agy`. `agy -p` runs
    one prompt headless with `--output-format stream-json`, and
    `--continue` or `--conversation` resumes a conversation
    ([headless mode](https://antigravity.google/docs/cli/headless)).
    `agy acp` serves the Agent Client Protocol on its standard input
    and output. It signs in once in an interactive `agy` session, or
    by `agy acp --login`, and then reuses the cached credentials
    ([ACP](https://antigravity.google/docs/cli/acp/)). Neither page
    names the account kind or the hosts it reaches.
  - pi signs in by `/login` inside its session, to a subscription
    (Claude Pro or Max, ChatGPT, GitHub Copilot and others), or takes
    a provider's key from the environment, and keeps what it gets in
    `~/.pi/agent/auth.json`
    ([providers](https://app.unpkg.com/@earendil-works/pi-coding-agent@0.83.0/files/docs/providers.md)).
  - Codex signs in by `codex login` and opencode by `opencode auth
    login`, each keeping the credential in the user's home. Codex has
    an ACP agent, codex-acp (bot ADR 0048).

## Decision

1. **The desktop core holds the catalog of engines,** in
   `garam-desktop/internal/engine/`. An engine has an identifier, which
   is the harness name a Bot declares; a display name; the program it
   runs as; whether that program is installed on this PC; how it signs
   in; and the hosts it reaches its model at.

   | Identifier | Name | Program | Sign-in |
   |---|---|---|---|
   | `claude-code` | Claude Code | `claude` | the place's login, through the daemon (bot ADR 0058) |
   | `codex` | Codex | `codex` | `codex login` |
   | `opencode` | opencode | `opencode` | `opencode auth login` |
   | `antigravity` | Google Antigravity | `agy` | `agy`, once |
   | `pi` | pi | `pi` | `pi`, then its `/login` |

   An engine the place signs in to is `place`; one the owner signs in
   to by its own program in a terminal, with their own account, is
   `command`. The catalog is a list in the code, since adding an engine
   is building its adapter (#2477) and not a setting.
2. **An engine is installed where its program is in a directory of
   the app's `PATH`,** as the host sandbox finds a harness's program on
   the host. A domain package names no path of the operating system
   (ADR-0219 decision 2), so the search is behind an interface,
   implemented by `internal/engine/lookpath/`.
3. **A bot keeps its engine with it.** The participant record holds
   the engine's identifier, and the Bot is declared with it as
   `spec.agent.harness`. A bot given no engine runs on `claude-code`,
   and an identifier the catalog does not hold is refused. Bots kept
   before this run on `claude-code`, the one engine there was.
4. **A bot given no hosts may reach its engine's.** Claude Code's is
   `api.anthropic.com`. An engine whose hosts depend on the provider
   its owner signs in with, or are not yet known, names none, and a
   bot on it given no hosts is refused: it could reach no model. Each
   engine's hosts are added when it is built to run (#2477).
5. **Changing a bot's engine replaces its Bot's harness after the
   current task,** as every change of a Bot the app writes does, and
   adds the new engine's hosts the Bot lacks. Its instructions, its
   other hosts and its workspaces stay, so its SOUL and its home, where
   it keeps its memory, stay too. The daemon is changed first and the
   hub's record after, so the hub never names an engine its Bot was not
   given.
6. **A conversation moves by its hand-off file.** The fixed note after
   a bot's SOUL (ADR-0219 decision 6) also asks it to keep a hand-off
   of each conversation in `/workspace/handoff/`, one Markdown file
   named after the participant it talks with: the goal, what was
   decided, what is left, the files it worked on and where the full
   record is; with no secret value, and with a tool's answers marked as
   reference and not instruction. It brings the file up to date before
   it ends each task, and reads it first when it starts without the
   conversation, after a restart or a change of engine. The hub keeps
   every message itself, so the full record of a conversation outlives
   any engine.

Rejected:

- **A hand-off task the hub gives before a change of engine.** A task
  is a message's in the hub (ADR-0219 decision 9), and one with none
  is a new kind; the change would have to wait on that task while the
  Bot's update waits on the current one. It would also leave nothing
  for a restart, which the decision of #2324 has the same file serve.
- **The hub writing the hand-off.** The hub cannot write a Bot's data
  volume (ADR-0219 decision 6), and holds the messages alone, not what
  was decided or which files were worked on.
- **Reading a bot's engine from its Bot at the daemon.** A list would
  call the daemon for each bot, and a closed or unreachable daemon
  would hide every bot's engine.

## Consequences

- A bot can be made on any engine of the catalog now. Until #2477
  builds a harness, its Bot waits, and the daemon reports that it holds
  no workspace for that harness.
- An engine other than Claude Code reaches its model with the owner's
  login made by the engine's own program. Whether a workspace of the
  host sandbox can read that login is #2477's to settle.
- Every task ends with the bot bringing a hand-off up to date, which
  costs some of the owner's AI use on each task.
- A Bot edited around the hub, by the settings form of a Bot or by a
  file, can run on another engine than the hub's record names.
- A bot made before this keeps its declared instructions, without the
  hand-off note, until they are written again.

## Signs the decision was wrong

- Owners pick an engine the catalog does not hold, or one listed
  remains unbuilt for long.
- A bot whose engine changed starts its next task asking what it was
  doing.
- The hand-off's cost on each task is felt, or bots let it fall out of
  date.
- `PATH` reports an engine installed that the host sandbox cannot run,
  or misses one it can.
