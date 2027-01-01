-- What this does to stored rows: nothing. A mark that named its
-- organization is carried and forgotten as before.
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
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id);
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
                || '/iam/bot/' || (v_row->>'id'));
        END IF;
    ELSIF TG_TABLE_NAME = 'registered_bots' THEN
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn', v_row->>'org_grn');
    ELSE
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn');
    END IF;
    RETURN NULL;
END
$$;
