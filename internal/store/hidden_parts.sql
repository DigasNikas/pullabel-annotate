-- Version 8: which parts of an MR the dataset's raters don't see while
-- labeling (title, description, changes, …), as a JSON list. Empty: they see
-- everything, as before this version.

ALTER TABLE datasets ADD COLUMN hidden_parts TEXT NOT NULL DEFAULT '[]';
