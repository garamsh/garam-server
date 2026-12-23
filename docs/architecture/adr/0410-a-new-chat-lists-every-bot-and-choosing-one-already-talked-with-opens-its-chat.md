# ADR 0410: A new chat lists every bot, and choosing one already talked with opens its chat

> Status: accepted
> Date: 2026-12-23

The desktop's new chat lists every bot; the console's listed only those
with no chat yet, so a bot one had talked with could not be found there,
and with every bot talked with there was nothing to start. It amends
[ADR-0276](./0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)
decision 7 and
[ADR-0389](./0389-an-unread-chat-is-a-dot-and-a-new-chat-is-chosen-in-a-dialog.md)
decision 2 in which bots are offered. Their other words stand.

## Decision

1. **A new chat offers every bot one can write to,** whether or not a
   chat with it exists. Choosing one already talked with opens that chat.

## Consequences

- The console and the desktop offer the same bots.
- The offer is no longer a way to see which bots have no chat yet; the
  list of chats says which have one.
