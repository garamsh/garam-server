-- The W3C traceparent of the request that wrote a declaration's latest
-- revision, which the declarations answer carries on the change so the
-- connector's apply and the operator's reconcile continue that trace
-- (garam#3102, garam ADR-0339, cluster-connection DECL-18). NULL where
-- the request was in no recorded trace. Telemetry, not content: nothing
-- is decided by it. The log keeps the value of the revision each of its
-- changes wrote, a delete none.
ALTER TABLE bot_declarations ADD COLUMN traceparent text;
ALTER TABLE bot_declaration_changes ADD COLUMN traceparent text;
