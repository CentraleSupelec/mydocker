-- Deletes duplicate rows of activity_log_records (Trello 2bX8dgrw).
--
-- Rows are identical when user_id, user_email, model_name, model_id and action are equal (NULL
-- equals NULL, NULL does not equal '') and created_on falls in the same clock hour
-- (date_trunc('hour', created_on)). A group of more than two such rows is reduced to its lowest
-- id. A row with a NULL created_on is never deleted, and neither is a row another table
-- references through a foreign key: those are looked up at run time.
--
-- Usage (psql 13 or later, not inside --single-transaction):
--   psql -X -v ON_ERROR_STOP=1 [-v batch_size=N] [-v apply=1] -f scripts/sql/dedupe-activity-log-records.sql
-- Without apply=1 the script only prints rows_to_delete=<n> and deletes nothing. With apply=1 it
-- prints rows_to_delete=<n>, deletes in transactions of at most batch_size rows (default 10000),
-- each committed before the next, and prints deleted=<n>. It does not VACUUM: freeing the disk
-- space is a separate step done by hand.
--
-- How it scales: the table is walked by id in slices of batch_size ids, through the primary key,
-- once to count and, with apply=1, once more to delete. Ids grow with time, so the rows of one
-- group lie close together: a temporary table keeps, per group seen lately, how many rows were
-- seen and the second lowest id (deleted once a third row shows up). A group whose hour is more
-- than an hour before the earliest hour of the current slice is dropped from it, so it holds
-- groups, never the rows to delete. A row inserted out of id order may then start a new partial
-- group and escape reduction; a partial group never has more rows than the real one and every
-- row it deletes has a lower id in its group, so nothing outside the rule is deleted.

\if :{?apply}
\else
\set apply 0
\endif
\if :{?batch_size}
\else
\set batch_size 10000
\endif
SELECT set_config('dedupe.apply', :'apply', false) AS apply_setting,
       set_config('dedupe.batch_size', :'batch_size', false) AS batch_size_setting \gset

DO $$
DECLARE
    apply boolean := current_setting('dedupe.apply') = '1';
    batch_text text := current_setting('dedupe.batch_size');
    batch_size int;
    fk record;
    referenced text := '';
    slice_sql text;
    max_id bigint;
    lo bigint;
    victims bigint[];
    victim_count int;
    min_hour timestamp;
    i int;
    batch_deleted bigint;
    to_delete bigint;
    deleted bigint := 0;
BEGIN
    IF batch_text !~ '^[0-9]{1,9}$' THEN
        RAISE EXCEPTION 'batch_size must be a positive integer up to 999999999, got "%"', batch_text;
    END IF;
    batch_size := batch_text::int;
    IF batch_size = 0 THEN
        RAISE EXCEPTION 'batch_size must be a positive integer up to 999999999, got "%"', batch_text;
    END IF;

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

    -- Per group (its fields and hour as one text key, which tells NULL from ''): rows seen so far
    -- and the second lowest id, still there while only two rows were seen.
    CREATE TEMPORARY TABLE dedupe_groups (
        group_key text PRIMARY KEY,
        group_hour timestamp NOT NULL,
        rows_seen bigint NOT NULL,
        second_id bigint
    );

    -- One slice [$1, $2): records the slice in dedupe_groups and returns the rows it makes
    -- deletable (every row past the first of a group of three or more, and the second row of a
    -- group that reaches three here), referenced rows left out, and the slice's earliest hour.
    slice_sql := '
        WITH s AS (
            SELECT id, date_trunc(''hour'', created_on) AS group_hour,
                   row(user_id, user_email, model_name, model_id, action,
                       date_trunc(''hour'', created_on))::text AS group_key
              FROM activity_log_records
             WHERE id >= $1 AND id < $2 AND created_on IS NOT NULL
        ), p AS (
            SELECT s.id, s.group_hour, s.group_key, g.rows_seen AS prev_seen, g.second_id,
                   coalesce(g.rows_seen, 0) + row_number() OVER w AS pos,
                   coalesce(g.rows_seen, 0) + count(*) OVER w AS total
              FROM s LEFT JOIN dedupe_groups g USING (group_key)
            WINDOW w AS (PARTITION BY s.group_key ORDER BY s.id
                         ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING)
        ), seen AS (
            INSERT INTO dedupe_groups (group_key, group_hour, rows_seen, second_id)
            SELECT group_key, group_hour, max(total),
                   coalesce(max(second_id), min(id) FILTER (WHERE pos = 2))
              FROM p
             GROUP BY group_key, group_hour
            ON CONFLICT (group_key) DO UPDATE
               SET rows_seen = EXCLUDED.rows_seen, second_id = EXCLUDED.second_id
        )
        SELECT (SELECT array_agg(a.id ORDER BY a.id)
                  FROM activity_log_records a
                 WHERE a.id IN (SELECT id FROM p WHERE pos >= 2 AND total >= 3
                                UNION
                                SELECT second_id FROM p WHERE prev_seen = 2 AND total >= 3)'
                       || referenced || '),
               (SELECT min(group_hour) FROM s)';

    -- Rows inserted while the script runs are left alone.
    SELECT max(id) INTO max_id FROM activity_log_records;

    -- Pass 1 counts; pass 2, with apply=1 only, deletes.
    FOR pass_no IN 1 .. CASE WHEN apply THEN 2 ELSE 1 END LOOP
        TRUNCATE dedupe_groups;
        to_delete := 0;
        SELECT min(id) INTO lo FROM activity_log_records;
        WHILE lo IS NOT NULL AND lo <= max_id LOOP
            EXECUTE slice_sql INTO victims, min_hour USING lo, least(lo + batch_size, max_id + 1);
            victim_count := coalesce(array_length(victims, 1), 0);
            to_delete := to_delete + victim_count;
            IF pass_no = 2 THEN
                -- A slice may free more than batch_size rows (second rows of earlier slices).
                i := 1;
                WHILE i <= victim_count LOOP
                    DELETE FROM activity_log_records WHERE id = ANY (victims[i : i + batch_size - 1]);
                    GET DIAGNOSTICS batch_deleted = ROW_COUNT;
                    deleted := deleted + batch_deleted;
                    COMMIT;
                    i := i + batch_size;
                END LOOP;
            END IF;
            DELETE FROM dedupe_groups WHERE group_hour < min_hour - interval '1 hour';
            COMMIT;
            SELECT min(id) INTO lo FROM activity_log_records WHERE id >= lo + batch_size;
        END LOOP;
        IF pass_no = 1 THEN
            RAISE NOTICE 'rows_to_delete=%', to_delete;
        END IF;
    END LOOP;

    DROP TABLE dedupe_groups;
    IF apply THEN
        RAISE NOTICE 'deleted=%', deleted;
    END IF;
END
$$;
