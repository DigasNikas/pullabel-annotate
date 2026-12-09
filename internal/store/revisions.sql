-- Version 6: which revision of an MR was added, beside the merge commit. The
-- head commit is the MR's last commit, whose diff raters read. The base commit
-- is what that diff was taken against. NULL for MRs added before this version.
-- (Migrations are split on semicolons, so comments here must not contain one.)

ALTER TABLE items ADD COLUMN head_sha TEXT;
ALTER TABLE items ADD COLUMN base_sha TEXT
