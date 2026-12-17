# ADR 0310: A default-cluster bot that waits for a machine, is past its plan's cap or fills its disk says so with a reason of its own, which the platform keeps and the pages word

> Status: accepted; amended by
> [ADR-0325](./0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md) and
> [ADR-0326](./0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)
> Date: 2026-12-15

Drafted for #2743, #2744 and #2747. It completes what
[ADR-0247](./0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
decision 1 decided and
[ADR-0283](./0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md)
left without a producer the pages can read: the cluster's queue, the
plan's cap of concurrent bots and the plan's disk for each bot.

## Context

- **The queue was built and named nothing of its own.** ADR-0283 holds
  the cluster at its cap and orders the rest, and reports a queued Bot as
  interface 1's `WaitingForWorkspace` with its position in the message.
  That reason also means a workspace that is not ready for any other
  cause, the pages read reasons and never the message (REP-9 makes the
  message display data), so neither the desktop nor the console could
  say that a bot waits in a queue, nor where. A freed place reached the
  next Bot only on its 15-second poll.
- **The plan's cap refused and told no one.** The connector refuses a
  Bot past its organization's plan's cap of concurrent bots, and the
  namespace's quota refuses one the count missed, as interface 4's
  `refused` with the reason in the message (#2723). The platform keeps
  the message as display data and judged such a bot `Unknown`,
  `NotReported`: no notice, nothing the organization's administrators
  were told, nothing a page could word.
- **The plan's disk sized a Machine and stopped nothing.** The connector
  stamps each Bot with the plan's disk (`bot.garam.sh/machine-disk`) and
  the manager makes its Machine's data volume that size, so a bot that
  fills it fails at its next write, keeps its place in the cap, and
  nobody is told.

## Decision

1. **A queued Bot reports STA-2's `Queued`.** Interface 1's release
   0.12.0 adds the reason `Queued`: the place holds the Bot back until
   its cluster has room for its workspace, and the condition's message
   carries its place as `position N of M`. The manager writes it on
   `Available` and on `Running`; the platform takes it as a reason
   STA-2 names; the desktop words it in English and Korean with the
   position read from that phrase, and the console words it without. A
   reader of an earlier release acts on the condition's `status` alone
   (VER-2). This supersedes ADR-0283 decision 7's use of
   `WaitingForWorkspace` and its declined "a new condition reason".
2. **A freed place wakes the queue.** A pass of the manager that
   deletes a Machine wakes every Bot whose `Running` reason is `Queued`
   through a channel source of the Bot controller, so the first of the
   queue takes the place at once; the order stays ADR-0283's, derived at
   each pass. The 15-second poll stays for a process that ended.
3. **A refusal past the plan's cap carries a reason garam acts on.**
   Interface 4's release 0.7.0 lets a `refused` outcome carry `reason`,
   and names `concurrentBotCap`; the connector sets it on both its own
   count's refusal and the quota's. REP-11 judges a bot with no
   `Available` condition whose declaration is so refused `False`,
   `ConcurrentBotCap`, ahead of `NotReported`, for the place said why it
   does not run it. The platform keeps a `concurrent-bot-cap` notice
   naming the bot once for each change into that verdict on a metered
   instance, as it keeps `egress-limit` (migration 000137); the desktop
   tells the organization's owners and administrators and words it on
   the usage page in English and Korean, and the console words it on
   the bot as not placed.
4. **A bot that fills its disk is stopped and says so.** On each pass
   over a running Machine the manager runs the runtime's own
   `garam-bot disk /data` in it, which answers the data volume's size
   and the room an unprivileged writer has left as JSON (`statfs`, so
   the distroless image needs no `df`). Where no room is left it stops
   the Machine through the provider's `Stop` and reports interface 1's
   release 0.12.0 reason `DiskFull` on `Available` and on `Running`. A
   stopped Machine holds no place of the cap and its Bot no place in
   the queue, so the stop wakes the queue as a deletion does (decision
   2); the Machine and its data stay until the Bot is deleted, and no
   pass starts it again. A Machine its place stopped, as the host does
   past its egress limit, is reported the same way with the place's
   reason (`EgressLimit`), and a reason this release does not name as
   `Stopped`. The platform keeps a `disk-full` notice naming the bot as
   it keeps `egress-limit` (migration 000138); the desktop tells the
   organization's owners and administrators and words it on the usage
   and bot pages in English and Korean, and the console words it on the
   bot as stopped. A start on an administrator's word follows the
   carrier #2936 decides.

## Consequences

- The queue's position is part of interface 1's contract, in the
  message's words `position N of M`, so a reader may parse it; the rest
  of the message stays display data.
- The manager runs one short exec in each running Machine on each pass,
  bounded to 30 seconds; a measure that fails is an error of the pass,
  which is retried, and stops nothing.
- A bot that only nears its disk is not told; the stop is the first
  word.

## Declined

- **Reading the refusal's message.** REP-9 makes a message display
  data, and a server that parsed one would break on its next wording.

- **A structured field for the position.** A Kubernetes condition has
  none, and a status field of the Bot would be a new member of
  interface 1 for one reason's sake.

- **Deleting the Machine of a bot that fills its disk.** It would free
  the place as a stop does and lose the bot's data with it.

- **Measuring with the image's `df`.** The runtime image is distroless
  and has none; the runtime's own verb needs nothing more in the image.
