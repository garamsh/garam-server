-- Who may give a cluster's bot work is one guardrail the policy service
-- keeps; this is which one (ADR-0475 decision 12).
--
-- What this adds:
--   bot_work_settings.guardrail_grn: the guardrail the screen wrote.
--   bot_work_settings.changed_at may be empty: a row made for a
-- guardrail alone holds a switch nobody touched.
SET LOCAL lock_timeout = '5s';

ALTER TABLE bot_work_settings
    ADD COLUMN guardrail_grn text,
    ALTER COLUMN changed_at DROP NOT NULL;
