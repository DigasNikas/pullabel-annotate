-- Version 7: answers that were changed or taken back, for the export's
-- history. key is NULL for a skip. answered_at is when the replaced answer
-- was given (NULL for skips recorded before skip times were kept).
-- replaced_by is label, skip or take_back.
-- (Migrations are split on semicolons, so comments here must not contain one.)

CREATE TABLE replaced_answers (
    dataset_id  TEXT NOT NULL,
    project_id  BIGINT NOT NULL,
    mr_iid      BIGINT NOT NULL,
    rater_id    BIGINT NOT NULL,
    key         TEXT,
    answered_at TEXT,
    replaced_at TEXT NOT NULL,
    replaced_by TEXT NOT NULL,
    FOREIGN KEY (dataset_id, project_id, mr_iid) REFERENCES items(dataset_id, project_id, mr_iid) ON DELETE CASCADE
);

CREATE INDEX replaced_answers_by_item ON replaced_answers (dataset_id, project_id, mr_iid, rater_id)
