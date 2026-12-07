-- Version 3: when each skip happened, for the export. Skips recorded before
-- this version have no time.

ALTER TABLE skips ADD COLUMN skipped_at TEXT;
