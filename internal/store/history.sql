-- Version 2: each dataset's history. Who changed it, when, and how, written
-- in the same transaction as the change. detail is JSON. Never MR content.

CREATE TABLE dataset_events (
    id         TEXT PRIMARY KEY,
    dataset_id TEXT NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    seq        BIGINT NOT NULL,
    at         TEXT NOT NULL,
    actor_id   BIGINT NOT NULL,
    actor      TEXT NOT NULL,
    kind       TEXT NOT NULL,
    detail     TEXT NOT NULL
);

CREATE INDEX dataset_events_by_dataset ON dataset_events (dataset_id, seq);
