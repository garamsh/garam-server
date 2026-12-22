SET LOCAL lock_timeout = '5s';

DROP INDEX personal_bots_name_on_pc;
ALTER TABLE personal_bots
    DROP CONSTRAINT personal_bots_pc_name_of_pc,
    DROP COLUMN pc_name,
    DROP COLUMN pc;
