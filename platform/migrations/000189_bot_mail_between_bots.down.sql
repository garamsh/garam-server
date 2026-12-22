DROP TRIGGER bot_mail_clear_registration ON registered_bots;
DROP FUNCTION bot_mail_clear_registration();
DROP TRIGGER bot_mail_clear_declaration ON bot_declarations;
DROP FUNCTION bot_mail_clear_declaration();

-- Before this version mail was between a member and a registered bot
-- alone, so the rest has no place in the table.
DELETE FROM registered_bot_mail m
WHERE m.from_bot_grn IS NOT NULL OR NOT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = m.bot_grn);

DROP INDEX registered_bot_mail_answer_idx;
CREATE UNIQUE INDEX registered_bot_mail_answer_idx ON registered_bot_mail (in_reply_to)
    WHERE direction = 'out';
DROP INDEX registered_bot_mail_from_bot_idx;

ALTER TABLE registered_bot_mail
    DROP CONSTRAINT registered_bot_mail_bot_writes_in,
    DROP CONSTRAINT registered_bot_mail_one_writer,
    DROP COLUMN from_bot_grn,
    ALTER COLUMN person_grn SET NOT NULL,
    ADD CONSTRAINT registered_bot_mail_bot_grn_fkey FOREIGN KEY (bot_grn) REFERENCES registered_bots (grn) ON DELETE CASCADE;

DROP FUNCTION bot_mail_org(text);
