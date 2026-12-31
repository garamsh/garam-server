DROP TABLE connection_tools;

ALTER TABLE connections
    DROP COLUMN account,
    DROP COLUMN number,
    DROP COLUMN called;
