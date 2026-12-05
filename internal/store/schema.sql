-- Portable schema: runs unchanged on SQLite and Postgres.
-- Times are RFC 3339 UTC text, booleans are 0/1 integers, lists are JSON text.
-- Never add columns for MR content, titles, paths, branch names, authors or tokens.

CREATE TABLE datasets (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    owner_id           BIGINT NOT NULL,
    raters_per_mr      INTEGER NOT NULL,
    exclude_authors    INTEGER NOT NULL,
    source_project_ids TEXT NOT NULL,
    created_at         TEXT NOT NULL
);

CREATE TABLE label_keys (
    dataset_id TEXT NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    retired    INTEGER NOT NULL DEFAULT 0,
    position   INTEGER NOT NULL,
    PRIMARY KEY (dataset_id, key)
);

CREATE TABLE dataset_members (
    dataset_id TEXT NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    ref        TEXT NOT NULL,
    PRIMARY KEY (dataset_id, kind, ref)
);

CREATE TABLE items (
    dataset_id TEXT NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    project_id BIGINT NOT NULL,
    mr_iid     BIGINT NOT NULL,
    merge_sha  TEXT NOT NULL,
    sampled_by TEXT NOT NULL,
    added_at   TEXT NOT NULL,
    seq        BIGINT NOT NULL,
    PRIMARY KEY (dataset_id, project_id, mr_iid)
);

CREATE TABLE labels (
    dataset_id TEXT NOT NULL,
    project_id BIGINT NOT NULL,
    mr_iid     BIGINT NOT NULL,
    rater_id   BIGINT NOT NULL,
    key        TEXT NOT NULL,
    labeled_at TEXT NOT NULL,
    PRIMARY KEY (dataset_id, project_id, mr_iid, rater_id),
    FOREIGN KEY (dataset_id, project_id, mr_iid) REFERENCES items(dataset_id, project_id, mr_iid) ON DELETE CASCADE
);

CREATE TABLE skips (
    dataset_id TEXT NOT NULL,
    project_id BIGINT NOT NULL,
    mr_iid     BIGINT NOT NULL,
    rater_id   BIGINT NOT NULL,
    PRIMARY KEY (dataset_id, project_id, mr_iid, rater_id),
    FOREIGN KEY (dataset_id, project_id, mr_iid) REFERENCES items(dataset_id, project_id, mr_iid) ON DELETE CASCADE
);

CREATE TABLE sessions (
    id          TEXT PRIMARY KEY,
    user_id     BIGINT NOT NULL,
    username    TEXT NOT NULL,
    group_paths TEXT NOT NULL,
    admin       INTEGER NOT NULL,
    expires_at  TEXT NOT NULL
);
