SET LOCAL lock_timeout = '5s';
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- An account whose identifier was drawn is found by its row alone.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE grn LIKE 'grn:root/iam/user/usr-%') THEN
        RAISE EXCEPTION 'accounts made since are found through user_sign_ins alone; 000218 cannot be undone';
    END IF;
END;
$$;

ALTER TABLE oauth_states DROP COLUMN age_confirmed;
DROP TABLE user_sign_ins;
