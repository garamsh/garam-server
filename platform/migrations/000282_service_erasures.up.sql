-- Erasing a person or an organization is asked of every service and ends
-- with its answer (ADR-0467 decision 15).
SET LOCAL lock_timeout = '5s';

-- No foreign key: the row is the record that a service erased, and a
-- person's stays after the person is gone. An organization's are taken
-- away when one of the same name begins to be erased.
CREATE TABLE service_erasures (
    subject_grn text NOT NULL,
    service     text NOT NULL,
    asked_at    timestamptz NOT NULL DEFAULT now(),
    done_at     timestamptz,
    -- Whether the base ran the service's declaration itself, the service
    -- not having said done in time.
    declared    boolean NOT NULL DEFAULT false,
    PRIMARY KEY (subject_grn, service)
);

-- From erasing_at on the deletion is not taken back and does not lapse,
-- and the organization is closed. erasing_by is who it ends the
-- organization's apps as, where no request finishes it.
ALTER TABLE org_deletions
    ADD COLUMN erasing_at timestamptz,
    ADD COLUMN erasing_by text;

-- A row of the Inbox is deleted a year after it came (ADR-0467 decision
-- 12).
CREATE INDEX inbox_rows_at ON inbox_rows (at);
