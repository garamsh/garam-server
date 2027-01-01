# ADR 0491: A message or a chat turn wakes its bot's held poll as it is stored, and the poll reads again every five seconds besides

> Status: accepted, built; amends
> [ADR-0013](./0013-agent-messaging.md) (the delivery latency is a poll
> interval),
> [ADR-0194](./0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md)
> (nothing wakes a held poll) and
> [ADR-0360](./0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)
> (the chat's poll is the mailbox's)
> Date: 2027-01-01

## Context

A claim that waits read the queue again every 250 milliseconds, and the
chat's poll did the same. A bot with nothing to do made 121 claims in one
wait of 30 seconds at each of the two, and a message reached a waiting bot
a quarter of a second late at worst.

A declaration already wakes the polls held on its record through Postgres
(ADR-0187), over the one connection a process listens with.

## Decision

1. **What may make a message or a turn ready announces the bot**, in the
   transaction that writes it: the store of a message or a turn, a claim
   its holder gives back, and a turn that was not given to the bot. The
   announcement is the bot's GRN and nothing else.
2. **A poll waits before it reads.** What is stored between the two wakes
   it.
3. **A poll reads again within five seconds besides**, each time a little
   sooner by chance, so that polls woken together do not stay together.
   A lease that runs out is no write and nobody announces it. An
   announcement that was lost, and one a release of before does not make,
   are found the same way.
4. **A process that hears again after it did not** has every poll it holds
   read once.

## Alternatives rejected

- **A trigger on the two tables.** It would announce every claim and
  renewal as well, or say a second time what makes a message ready, which
  the claim's own statement says.
- **Announcing the message.** Postgres shows an announcement to everyone
  who listens, and the poll reads the queue in any case.
- **No reading again.** A lease that ran out would wait for the next
  message, or for the poll to end.

## Consequences

- A waiting bot is handed a message as it is stored. An idle one makes 8
  claims in a wait of 30 seconds.
- A message whose lease ran out goes out again up to five seconds after,
  where it was a quarter of a second.
- While a release of before still stores messages, as in a rolling
  update, they are up to five seconds late.
- Transactions that announce commit one after another, by a lock Postgres
  holds over the whole database.

## Signs the decision was wrong

- Commits that store messages wait for each other in Postgres's own
  statistics.
- Bots lose their work often enough that five seconds more before it is
  handed on is noticed.
