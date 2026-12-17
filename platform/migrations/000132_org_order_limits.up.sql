-- The limits an organization sets on the orders its products receive
-- (ADR-0284). The platform sets none: NULL is no limit, and every
-- organization starts with both NULL.
ALTER TABLE orgs
    ADD COLUMN orders_per_month integer CHECK (orders_per_month BETWEEN 1 AND 1000000),
    ADD COLUMN orders_per_person_day integer CHECK (orders_per_person_day BETWEEN 1 AND 1000000);
