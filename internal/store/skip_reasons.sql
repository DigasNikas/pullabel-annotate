-- Version 4: why a rater skipped, when the app knows. Only "no_access" (the
-- rater couldn't open the MR on GitLab) for now. NULL means no reason given.

ALTER TABLE skips ADD COLUMN reason TEXT;
