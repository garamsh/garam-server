-- Which public skill a version of an organization's skill is from
-- (garam ADR-0431). None of it is a skill's text: it is what garam's
-- public list says of the entry, so it is not sealed.
--
-- What this does to stored rows: nothing. A version applied before is
-- from no public skill.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_skill_versions
    ADD COLUMN source_skill        text,
    ADD COLUMN source_version      integer CHECK (source_version > 0),
    ADD COLUMN source_sha256       text,
    ADD COLUMN source_author       text,
    ADD COLUMN source_repository   text,
    ADD COLUMN source_commit       text,
    ADD COLUMN source_license      text,
    ADD COLUMN source_license_text text,
    ADD CONSTRAINT org_skill_versions_source_whole CHECK (num_nulls(
        source_skill, source_version, source_sha256, source_author,
        source_repository, source_commit, source_license, source_license_text
    ) IN (0, 8));

CREATE INDEX org_skill_versions_source ON org_skill_versions (org_grn, source_skill)
    WHERE source_skill IS NOT NULL;
