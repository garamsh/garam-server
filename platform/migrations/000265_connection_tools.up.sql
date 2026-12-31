-- A service garam-server calls itself (ADR-0477 decisions 1 and 3). A
-- connection keeps the account the service named, a number that goes up
-- each time it is connected, and whether garam calls the service; every
-- connection there is was made for a gateway.
ALTER TABLE connections
    ADD COLUMN account text,
    ADD COLUMN number integer NOT NULL DEFAULT 1,
    ADD COLUMN called boolean NOT NULL DEFAULT false;

-- The tools last read of each such connection, and which replica's
-- reading is under way. A list goes with its connection.
CREATE TABLE connection_tools (
    org_grn    text NOT NULL,
    name       text NOT NULL,
    tools      jsonb NOT NULL DEFAULT '[]',
    -- NULL where no list was read yet.
    read_at    timestamptz,
    claimed_at timestamptz,
    PRIMARY KEY (org_grn, name),
    FOREIGN KEY (org_grn, name) REFERENCES connections (org_grn, name) ON DELETE CASCADE
);
