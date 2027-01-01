SET LOCAL lock_timeout = '5s';

-- Up to which of its numbers the service was told of an organization's
-- changes of who is in what (ADR-0473 decision 7). The platform counts
-- them and says so once it carried them. A row outlives its
-- organization, as the platform's count does.
CREATE TABLE org_carried (
    org_grn text   PRIMARY KEY,
    number  bigint NOT NULL CHECK (number > 0)
);
