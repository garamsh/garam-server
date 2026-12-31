-- A declared bot's marks name its organization, so that a change that was
-- asked about the bot is held to them (ADR-0473 decision 7). A declaration
-- is written under the organization's lock from here on.
--
-- What this does to stored rows: nothing. The api of before writes a
-- declaration without that lock while the two run side by side: it is
-- counted all the same, and may wait for a change of the organization.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION policy_outbox_track_bot() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' THEN
        PERFORM policy_outbox_mark('Iam::Bot',
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id, org_of_grn(v_row.instance_grn));
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_bot_link() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF v_row->>'kind' = 'Bot' THEN
            PERFORM policy_outbox_mark('Iam::BotLink',
                'grn:' || split_part(split_part(v_row->>'instance_grn', '/', 1), ':', 2)
                || '/iam/bot/' || (v_row->>'id'), org_of_grn(v_row->>'instance_grn'));
        END IF;
    ELSIF TG_TABLE_NAME = 'registered_bots' THEN
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn', v_row->>'org_grn');
    ELSE
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn');
    END IF;
    RETURN NULL;
END
$$;
