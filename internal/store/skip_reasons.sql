-- Version 4: why a rater skipped, when the app knows. Only "no_access" (the
-- rater couldn't open the MR on GitLab) for now. NULL means no reason given.
-- (Migrations are split on semicolons, so comments here must not contain one.)

ALTER TABLE skips ADD COLUMN reason TEXT;
