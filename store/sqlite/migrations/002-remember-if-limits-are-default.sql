CREATE TABLE installation (
    limits_by_default INTEGER NOT NULL
);

INSERT INTO installation (limits_by_default)
SELECT NOT EXISTS (SELECT 1 FROM entries);
