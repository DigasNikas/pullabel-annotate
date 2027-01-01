-- Postgres only, run after each migration: row-level security for every table
-- with a forge_id that doesn't have it yet.
--
-- The store's queries filter by forge themselves. This is for one that forgets:
-- it sees only the rows of the forge its transaction says it's for, '*' being
-- every forge, and none when the transaction doesn't say (see setForge).
-- FORCE, because Pullabel's own role owns the tables, and owners skip it
-- otherwise.
DO $$
DECLARE
    t regclass;
BEGIN
    FOR t IN
        SELECT c.oid
        FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = current_schema()
        JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'forge_id'
        WHERE c.relkind = 'r' AND NOT c.relrowsecurity
    LOOP
        EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($policy$
            CREATE POLICY one_forge ON %s
            USING      (current_setting('pullabel.forge_id', true) IN (forge_id, '*'))
            WITH CHECK (current_setting('pullabel.forge_id', true) IN (forge_id, '*'))
        $policy$, t);
    END LOOP;
END $$;
