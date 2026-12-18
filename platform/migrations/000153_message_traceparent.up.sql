-- The W3C traceparent of the request a message was stored under, which
-- a claim and a hand-out answer so the reader's work continues that
-- trace (garam#2961, garam ADR-0339). NULL where the request was in no
-- recorded trace. Telemetry, not content: completing a message keeps
-- it, as it keeps the key, and nothing is decided by it.
ALTER TABLE messages ADD COLUMN traceparent text;
