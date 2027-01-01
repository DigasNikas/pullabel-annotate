-- Portable schema: runs unchanged on SQLite and Postgres.
-- Times are RFC 3339 UTC text, booleans are 0/1 integers, lists are JSON text.
-- Never add columns for MR content, titles, paths, branch names, authors or tokens.
--
-- Every table but forges starts with the forge its rows belong to. It's part of
-- every primary key and of every reference to another table, so a row can't
-- point at another forge's, and deleting a forge deletes everything under it.

-- The forge connections people sign in to. No secrets: no forge needs one.
CREATE TABLE forges (
    id             TEXT PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL,
    kind           TEXT NOT NULL,
    url            TEXT NOT NULL,
    client_id      TEXT NOT NULL,
    token_login    INTEGER NOT NULL,
    allowed_groups TEXT NOT NULL,
    admins         TEXT NOT NULL,
    created_at     TEXT NOT NULL
);

-- hidden_parts are the parts of an MR raters don't see while labeling (title,
-- description, changes, …). Empty: they see everything.
CREATE TABLE datasets (
    forge_id           TEXT NOT NULL REFERENCES forges(id) ON DELETE CASCADE,
    id                 TEXT NOT NULL,
    name               TEXT NOT NULL,
    owner_id           BIGINT NOT NULL,
    source_project_ids TEXT NOT NULL,
    hidden_parts       TEXT NOT NULL,
    created_at         TEXT NOT NULL,
    PRIMARY KEY (forge_id, id)
);

CREATE TABLE label_keys (
    forge_id   TEXT NOT NULL,
    dataset_id TEXT NOT NULL,
    key        TEXT NOT NULL,
    retired    INTEGER NOT NULL DEFAULT 0,
    position   INTEGER NOT NULL,
    PRIMARY KEY (forge_id, dataset_id, key),
    FOREIGN KEY (forge_id, dataset_id) REFERENCES datasets(forge_id, id) ON DELETE CASCADE
);

CREATE TABLE dataset_members (
    forge_id   TEXT NOT NULL,
    dataset_id TEXT NOT NULL,
    kind       TEXT NOT NULL,
    ref        TEXT NOT NULL,
    PRIMARY KEY (forge_id, dataset_id, kind, ref),
    FOREIGN KEY (forge_id, dataset_id) REFERENCES datasets(forge_id, id) ON DELETE CASCADE
);

-- Each dataset's history: who changed it, when, and how, written in the same
-- transaction as the change. detail is JSON. Never MR content.
CREATE TABLE dataset_events (
    forge_id   TEXT NOT NULL,
    id         TEXT NOT NULL,
    dataset_id TEXT NOT NULL,
    seq        BIGINT NOT NULL,
    at         TEXT NOT NULL,
    actor_id   BIGINT NOT NULL,
    actor      TEXT NOT NULL,
    kind       TEXT NOT NULL,
    detail     TEXT NOT NULL,
    PRIMARY KEY (forge_id, id),
    FOREIGN KEY (forge_id, dataset_id) REFERENCES datasets(forge_id, id) ON DELETE CASCADE
);

CREATE INDEX dataset_events_by_dataset ON dataset_events (forge_id, dataset_id, seq);

-- The MRs in a dataset, by number and commit. The head commit is the MR's last
-- one, whose diff raters read. The base commit is what that diff was taken
-- against: NULL when the forge's search doesn't say.
CREATE TABLE items (
    forge_id   TEXT NOT NULL,
    dataset_id TEXT NOT NULL,
    project_id BIGINT NOT NULL,
    mr_iid     BIGINT NOT NULL,
    merge_sha  TEXT NOT NULL,
    head_sha   TEXT NOT NULL,
    base_sha   TEXT,
    sampled_by TEXT NOT NULL,
    added_at   TEXT NOT NULL,
    seq        BIGINT NOT NULL,
    PRIMARY KEY (forge_id, dataset_id, project_id, mr_iid),
    FOREIGN KEY (forge_id, dataset_id) REFERENCES datasets(forge_id, id) ON DELETE CASCADE
);

-- One answer per rater and MR: a label, or a skip when key is NULL.
-- skip_reason is set only when the app knows why, as with "no_access": the
-- rater couldn't open the MR on the forge.
CREATE TABLE answers (
    forge_id    TEXT NOT NULL,
    dataset_id  TEXT NOT NULL,
    project_id  BIGINT NOT NULL,
    mr_iid      BIGINT NOT NULL,
    rater_id    BIGINT NOT NULL,
    key         TEXT,
    skip_reason TEXT,
    answered_at TEXT NOT NULL,
    PRIMARY KEY (forge_id, dataset_id, project_id, mr_iid, rater_id),
    FOREIGN KEY (forge_id, dataset_id, project_id, mr_iid)
        REFERENCES items(forge_id, dataset_id, project_id, mr_iid) ON DELETE CASCADE
);

-- id is the SHA-256 of the cookie's value, not the value itself, so a copy of
-- the database can't be replayed as a cookie.
CREATE TABLE sessions (
    forge_id    TEXT NOT NULL REFERENCES forges(id) ON DELETE CASCADE,
    id          TEXT NOT NULL,
    user_id     BIGINT NOT NULL,
    username    TEXT NOT NULL,
    group_paths TEXT NOT NULL,
    admin       INTEGER NOT NULL,
    expires_at  TEXT NOT NULL,
    PRIMARY KEY (forge_id, id)
);
