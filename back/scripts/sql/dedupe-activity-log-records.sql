-- Deletes duplicate rows of activity_log_records (Trello 2bX8dgrw).
--
-- Rows are identical when user_id, user_email, model_name, model_id and action are equal (NULL
-- equals NULL, NULL does not equal '') and created_on falls in the same clock hour
-- (date_trunc('hour', created_on)). A group of more than two such rows is reduced to its lowest
-- id. A row with a NULL created_on is never deleted, and neither is a row another table
-- references through a foreign key: those are looked up at run time.
--
-- Usage (psql 13 or later, not inside --single-transaction):
--   psql -X -v ON_ERROR_STOP=1 -v apply=1 -f scripts/sql/dedupe-activity-log-records.sql
-- Without apply=1 the script deletes nothing. It does not VACUUM: freeing the disk space is a
-- separate step done by hand.

\if :{?apply}
\else
\set apply 0
\endif
SELECT :'apply' = '1' AS apply_dedupe \gset

\if :apply_dedupe
DO $$
DECLARE
    fk record;
    referenced text := '';
BEGIN
    -- One NOT EXISTS per foreign key pointing at activity_log_records, whatever its columns.
    FOR fk IN
        SELECT c.conrelid::regclass AS ref_table,
               (SELECT string_agg(format('r.%I = a.%I', rc.attname, tc.attname), ' AND ')
                  FROM unnest(c.conkey, c.confkey) AS k(ref_col, target_col)
                  JOIN pg_attribute rc ON rc.attrelid = c.conrelid AND rc.attnum = k.ref_col
                  JOIN pg_attribute tc ON tc.attrelid = c.confrelid AND tc.attnum = k.target_col) AS cond
          FROM pg_constraint c
         WHERE c.contype = 'f'
           AND c.confrelid = 'activity_log_records'::regclass
    LOOP
        referenced := referenced
            || format(' AND NOT EXISTS (SELECT 1 FROM %s r WHERE %s)', fk.ref_table, fk.cond);
    END LOOP;

    EXECUTE '
        DELETE FROM activity_log_records a
         USING (SELECT id,
                       min(id) OVER w AS keep_id,
                       count(*) OVER w AS group_size
                  FROM activity_log_records
                 WHERE created_on IS NOT NULL
                WINDOW w AS (PARTITION BY user_id, user_email, model_name, model_id, action,
                                          date_trunc(''hour'', created_on))) g
         WHERE a.id = g.id
           AND g.group_size > 2
           AND g.id <> g.keep_id' || referenced;
END
$$;
\endif
