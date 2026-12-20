-- garam offers no default bot cluster (garam ADR-0350, after ADR-0325),
-- so what ADR-0246 wrote goes: each instance of an installation of the
-- `garam-default-cluster` app, with its keys, registration tokens,
-- declarations and reports by ON DELETE CASCADE, then the
-- installations, the app, and the record of the operator that served
-- them. The outbox triggers on instances, installations and bot
-- declarations mark each delete, so the policy feed delivers it. Audit
-- rows that name these instances stay.

DO $$
DECLARE
    places integer;
BEGIN
    SELECT count(*) INTO places
    FROM instances i
    JOIN installations n ON n.grn = i.installation_grn
    WHERE n.app_grn = 'grn:root/iam/app/garam-default-cluster';
    RAISE NOTICE '000165: % default-cluster instance(s) removed', places;
END
$$;

DELETE FROM instances i
USING installations n
WHERE n.grn = i.installation_grn
  AND n.app_grn = 'grn:root/iam/app/garam-default-cluster';

DELETE FROM installations WHERE app_grn = 'grn:root/iam/app/garam-default-cluster';
DELETE FROM apps WHERE grn = 'grn:root/iam/app/garam-default-cluster';

DROP TABLE default_cluster_operator;
