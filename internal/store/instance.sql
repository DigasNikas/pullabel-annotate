-- Version 5: the tenant this database belongs to. One forge (kind and URL)
-- per database, stamped on first start and checked on every start after.

CREATE TABLE instance (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    forge     TEXT NOT NULL,
    forge_url TEXT NOT NULL
)
