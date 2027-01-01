-- The database `make dev` runs on, and its owner: an ordinary role, as an
-- install should have, so that row-level security applies to it too. Safe to
-- rerun: `make dev-db` runs this on a volume that's already set up.
SELECT 'CREATE ROLE pullabel_dev LOGIN PASSWORD ''pullabel_dev''' WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'pullabel_dev')\gexec
SELECT 'CREATE DATABASE pullabel_dev OWNER pullabel_dev' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_dev')\gexec
