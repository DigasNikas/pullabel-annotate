-- Version 5: the tenant this database belongs to. One forge (kind and URL)
-- per database, stamped on first start and checked on every start after.
-- (Migrations are split on semicolons, so comments here must not contain one.)

CREATE TABLE instance (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    forge     TEXT NOT NULL,
    forge_url TEXT NOT NULL
)
