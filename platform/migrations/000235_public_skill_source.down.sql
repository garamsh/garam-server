-- Each skill and its versions stay; which public skill they are from is
-- forgotten.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_skill_versions
    DROP COLUMN source_skill,
    DROP COLUMN source_version,
    DROP COLUMN source_sha256,
    DROP COLUMN source_author,
    DROP COLUMN source_repository,
    DROP COLUMN source_commit,
    DROP COLUMN source_license,
    DROP COLUMN source_license_text;
