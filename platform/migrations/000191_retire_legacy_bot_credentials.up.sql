-- A registered bot's own credential and the opaque token a connector
-- exchanged for a bot are no longer read or written (ADR-0377). Their
-- rows go now, so neither is accepted by a replica of the previous
-- release still serving. The tables stay for that release, which reads
-- and writes them; a later migration drops them.
DELETE FROM registered_bot_credentials;
DELETE FROM bot_tokens;
