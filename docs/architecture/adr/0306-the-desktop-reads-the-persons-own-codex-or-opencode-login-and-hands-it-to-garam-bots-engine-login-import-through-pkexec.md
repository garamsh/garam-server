# ADR 0306: The desktop reads the person's own Codex or opencode login and hands it to garam-bot's engine-login import through pkexec

> Status: accepted
> Date: 2026-12-14

Drafted for #2702.

## Context

- **What stood.** A bot on Codex or opencode runs on the owner's own
  login of the engine, which `garam-bot engine-login import HARNESS`
  copies into the daemon's engine login folder (garam-bot ADRs 0064 and
  0068). The first-run card showed that command as a hint (#2642): the
  folder is the daemon account's, so the unprivileged app could not run
  it, and the hint left out the `--dir` and the copy as root that the
  import needed.
- **What the app may do.** Its privileged calls are `pkexec` runs of a
  polkit action the daemon's package binds to one subcommand, which ask
  for an administrator's password: the unit's start, `garam-bot admit`
  (garam-bot ADR 0057) and `garam-bot developer-mode` (garam-bot ADR
  0078). This change crosses the boundary between the person's account
  and the daemon's login store, so it is reviewed on its own (AGENTS.md).

## Decision

1. **The app reads the login as the person.** `DaemonService.ImportEngineLogin`
   reads Codex's `auth.json` from `$CODEX_HOME`, `~/.codex` by default,
   or runs `opencode auth export`, as the person's account, which owns
   both. A login of more than 1 MiB is refused; no file, no `opencode`
   and an empty export answer `noLogin`, with nothing asked.
2. **Root receives it on standard input.** The core runs
   `pkexec garam-bot engine-login import codex|opencode` with the login
   on the program's standard input and no other argument. The package's
   action `sh.garam.bot.engine-login` asks for an administrator's
   password once, and the command, run by pkexec, takes no flag, writes
   the packaged daemon's folder and gives the copy to its account
   (garam-bot ADR 0089). Root reads no path of the person's and runs none
   of their programs.
3. **Outcomes as the admit's.** The answer is `imported`, `noLogin`,
   `noPkexec`, `refused` (the dialog dismissed or the password not
   accepted, pkexec's 126 and 127) or `failed` with what garam-bot or
   opencode said. The login is never logged, answered or kept: the
   core clears its copy once pkexec has run, and garam-bot prints
   nothing of it.
4. **The first-run card offers it beside the hint.** For codex and
   opencode, the engines whose login garam-bot imports, the card keeps
   the command hint and adds a button, "Give the daemon this PC's
   <engine> login", which says each outcome in English and Korean. Other
   engines keep the hint alone.

## Consequences

- Giving the daemon a login made with `codex login` or
  `opencode auth login` takes one password and no terminal. A daemon of
  an earlier package has no action and no `engine-login` command for
  pkexec, and the card shows garam-bot's or pkexec's failure.
- The import replaces the engine's first login; a further account is
  still added from the command line (garam-bot ADR 0070).
- The Claude login is out of scope: the daemon signs it in itself.
