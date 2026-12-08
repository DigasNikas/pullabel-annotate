-- One dev database per forge, picked from FORGE in dev/.env, plus one for
-- dev/smoke.sh. Safe to rerun: `make dev` runs it against existing volumes.
SELECT 'CREATE DATABASE pullabel_gitlab OWNER pullabel' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_gitlab')\gexec
SELECT 'CREATE DATABASE pullabel_github OWNER pullabel' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_github')\gexec
SELECT 'CREATE DATABASE pullabel_gitea OWNER pullabel' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_gitea')\gexec
SELECT 'CREATE DATABASE pullabel_forgejo OWNER pullabel' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_forgejo')\gexec
SELECT 'CREATE DATABASE pullabel_smoke OWNER pullabel' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'pullabel_smoke')\gexec
