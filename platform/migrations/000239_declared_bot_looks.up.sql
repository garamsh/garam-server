-- How a bot the organization declares is drawn, as a person chose
-- (ADR-0438). It is beside the declaration and no part of it, so that a
-- change of look writes no generation and no bot is started again. A
-- declared bot's identifier is never another bot's, so a row left by a
-- deleted declaration is nobody's look.
CREATE TABLE bot_looks (
    grn     text PRIMARY KEY CHECK (grn LIKE 'grn:%/iam/bot/%'),
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    look    jsonb NOT NULL CHECK (jsonb_typeof(look) = 'object')
);
