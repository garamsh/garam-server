-- The limit an organization sets on the hours its bots spend on the orders
-- its products receive (ADR-0284). The platform sets none: NULL is no
-- limit, and every organization starts with NULL.
ALTER TABLE orgs
    ADD COLUMN bot_hours_per_month integer CHECK (bot_hours_per_month BETWEEN 1 AND 1000000);
