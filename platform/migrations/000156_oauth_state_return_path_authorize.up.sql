-- A provider sign-in on the site lands on the issuer's authorization
-- request the site's `/login` continues to (garam ADR 0340), so the
-- destination held with a login's state is a console path or that
-- request, as `loginDestination` writes and `safeReturnPath` reads in
-- platform/internal/api/return_path.go. This widens the check 000110
-- narrowed to the console; the check holds the shape and the bound
-- where nothing else writes it.
ALTER TABLE oauth_states DROP CONSTRAINT oauth_states_return_path_check;
ALTER TABLE oauth_states ADD CONSTRAINT oauth_states_return_path_check
    CHECK (return_path IS NULL
        OR (octet_length(return_path) <= 2048
            AND (return_path = '/console'
                OR return_path LIKE '/console/%'
                OR return_path LIKE '/api/oauth/authorize?%')));
