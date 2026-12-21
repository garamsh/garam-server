# ADR 0364: A chat turn left unanswered is answered with a notice, turns are handed out in commit order, and the sender is rechecked at delivery

> Status: accepted; extends ADR-0360
> Date: 2026-12-21

Decided by Theo on 2026-12-21, Cupa's confirmation pending. Drafted for
the non-blocking points of the review of #133, which built ADR-0360's
chat turns.

## Context

- **A turn could end in silence.** ADR-0360 completes a turn when the
  bot's next poll acknowledges it, and the runtime acknowledges a turn
  whose reply failed three times as it does one it answered. A turn
  that spent its three attempts with none acknowledged was never
  handed out again and never completed. Either way the person's message
  stayed in the conversation with nothing after it.
- **`created_at` is not the order messages committed in.** Two posts
  to one bot can take their timestamps in one order and commit in the
  other, and `ClaimChatTurn` ordered by `created_at`. The chat's own
  order is `org_messages.seq`, assigned under the organization's chat
  lock (`LockOrgChat`), and a person reads their messages in it.
- **A turn outlives the checks that admitted it.** The post checks the
  bot's live declaration and the sender's `iam:bot.chat` on it
  (ADR-0303), and a turn can wait in the queue until the bot's process
  next polls. A declaration withdrawn or a permission revoked in
  between still handed the bot the turn as an instruction.

## Decision

1. **A turn no answer completed is answered with a notice in the bot's
   name.** A turn the bot's poll acknowledges with no reply is answered
   `The bot could not answer this message.`; so is a turn that spent
   its three attempts, which the bot's next poll completes before it
   claims. The notice is the turn's one answer, kept as `replyBotChat`
   keeps one: the bot's message in the conversation, to the person and
   replying to their message, written under `LockOrgChat` in the
   transaction that completes the turn. A reply that failed three times
   in the runtime is this case, since the runtime then acknowledges the
   turn.
2. **Turns are handed out in the order their messages committed.** A
   turn carries its message's `seq` (`message_seq`, migration 000169,
   backfilled from `org_messages`), and a claim takes the bot's oldest
   by it.
3. **A turn is rechecked when it is handed out.** A claim takes only a
   turn whose bot still has a live declaration, and before the turn is
   given the poll asks the policy decision whether its sender holds
   `iam:bot.chat` on the bot now. A sender it refuses is answered
   `This message was not given to the bot: you may no longer chat with
   it.`, the turn completes without reaching the bot, and the same poll
   claims the next. A bot whose declaration went is handed nothing, and
   its turns stay as they are.
4. **A poll the runtime stops waiting on keeps its turn.** The runtime
   lets a chat poll it no longer waits on finish and gives what it
   claimed at its next ask, so a turn garam claimed is not left to
   spend an attempt on a lease nobody holds (garam-bot ADR 0105,
   garamsh/garam#3239).

## Rejected alternatives

- **Retry a spent turn without limit.** A turn the runtime cannot
  answer would be claimed forever, and the person would still read
  nothing.
- **Leave the failure to the runtime.** A runtime that crashed or lost
  its token cannot write it, and a spent turn is exactly that case.
- **A sequence of the turns' own.** It orders turns by when their rows
  were written, which is the order `created_at` gave; the order the
  person reads is the chat's `seq`, which the turn now copies.
- **Drop a refused turn silently.** The person would read their message
  with nothing after it, which is the silence decision 1 removes.

## Consequences

- Every turn a person writes ends with an answer in the conversation:
  the bot's, or a notice in its name.
- A notice is a bot's message, so by ADR-0360 decision 6 it writes no
  turn.
- A sender whose permission was revoked learns it from the notice; a
  bot whose declaration went answers nothing until it is declared
  again.

## Signs the decision was wrong

- People read a notice as the bot's own words and act on it.
- Turns of a withdrawn bot pile up in the queue with no process left to
  poll them.
