# ADR 0486: A bot's answer ends its chat turn

> Status: accepted; amends
> [ADR-0360](./0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)
> (decision 3: the cursor of the next poll was the one thing that
> acknowledged a turn)
> Date: 2027-01-01

## Context

A cluster's bot acknowledges a chat turn by the cursor of its next poll,
which hands it another. A bot that stops after the work in hand polls no
more, and one that is cut off cannot. Its answer is in the conversation
and the turn is still open, so garam hands it to the bot's next process,
which does the work again. The second answer is dropped, and what the
work changed is changed twice.

The mailbox has a call that acknowledges and claims nothing (ADR-0205).
Since the bot's work comes from its chat alone (garam-bot ADR 0148), no
bot makes it.

## Decision

`replyBotChat` completes the turn it answers, in the transaction that
keeps the answer. The turn is not handed out again. The next poll's
cursor still acknowledges a turn that got no answer, and one that names
an answered turn is not refused.

A notice of garam's is no answer of the bot's and ends its turn as before.

## Rejected alternatives

- **A call that acknowledges a chat turn**, as the mailbox has. A bot cut
  off between its answer and the call would still be handed the turn
  again, and every bot of before would.

## Consequences

- A bot of before gains it with no new image.
- The work of a turn reads as ended when the answer is kept, not when the
  bot next polls. The contract has a bot send the last report of its work
  before its answer, so none is lost.
- A turn whose answer could not be posted is handed out again to a bot
  that stopped, as before.

## Signs the decision was wrong

- A bot has more to do for a turn after its answer, and loses it when it
  is cut off.
