DROP TABLE installation_tokens;
DROP TABLE app_keys;
ALTER TABLE installations DROP COLUMN accepted_actions;
ALTER TABLE apps
    DROP CONSTRAINT apps_review_whole,
    DROP COLUMN review_number,
    DROP COLUMN approved_number,
    DROP COLUMN review_actions,
    DROP COLUMN review_bot_hosting,
    DROP COLUMN rejection_reason,
    DROP COLUMN retiring;
DROP TRIGGER apps_slug_taken ON apps;
DROP FUNCTION app_slug_taken();
DROP TABLE app_slugs;
