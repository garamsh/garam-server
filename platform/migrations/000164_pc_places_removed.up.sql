-- A PC is not a place garam places an organization's bots on (garam
-- ADR-0331), so the PC places the desktop's Connect dialog registered go
-- (ADR-0349): each instance of kind `pc` of an installation of
-- `garam-bot-connector`, and with it, by ON DELETE CASCADE, its keys,
-- registration tokens, tokens, contact, declarations, reports, model
-- usage and bot tokens. An installation of `garam-bot-connector` that
-- held such an instance and holds no other goes with it. An installation
-- that also holds another instance, or held none, is a cluster's and
-- stays, and so does an instance of another kind or another app.
--
-- The outbox triggers on instances, installations and bot declarations
-- mark each delete, so the policy feed delivers it. Audit rows that name
-- these instances stay.

DO $$
DECLARE
    places integer;
BEGIN
    SELECT count(*) INTO places
    FROM instances i
    JOIN installations n ON n.grn = i.installation_grn
    WHERE n.app_grn = 'grn:root/iam/app/garam-bot-connector' AND i.kind = 'pc';
    RAISE NOTICE '000164: % PC place(s) removed', places;
END
$$;

DELETE FROM installations n
WHERE n.app_grn = 'grn:root/iam/app/garam-bot-connector'
  AND EXISTS (SELECT 1 FROM instances i WHERE i.installation_grn = n.grn AND i.kind = 'pc')
  AND NOT EXISTS (SELECT 1 FROM instances i WHERE i.installation_grn = n.grn AND i.kind <> 'pc');

DELETE FROM instances i
USING installations n
WHERE n.grn = i.installation_grn
  AND n.app_grn = 'grn:root/iam/app/garam-bot-connector'
  AND i.kind = 'pc';

UPDATE apps
SET description = 'Connects a cluster garam-bot runs on, and applies what garam declares for it.'
WHERE grn = 'grn:root/iam/app/garam-bot-connector';
