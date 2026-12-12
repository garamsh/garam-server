-- Cowork was removed (#2655), so the destination held with a login's
-- state is a console path and nothing else: `loginDestination` writes
-- no handoff, and `safeDestination` reads none. This narrows the check
-- 000065 widened for the cowork handoff; the check holds the shape and
-- the bound where nothing else writes it.
-- A row holding a cowork destination fails the narrower check, so it
-- goes first; a login's state lives ten minutes.
DELETE FROM oauth_states WHERE return_path LIKE '/handoff?app=cowork&next=%';
ALTER TABLE oauth_states DROP CONSTRAINT oauth_states_return_path_check;
ALTER TABLE oauth_states ADD CONSTRAINT oauth_states_return_path_check
    CHECK (return_path IS NULL
        OR (octet_length(return_path) <= 2048
            AND (return_path = '/console' OR return_path LIKE '/console/%')));
