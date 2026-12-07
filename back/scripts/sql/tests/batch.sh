#!/bin/sh
# Tests of how ../dedupe-activity-log-records.sql runs (dry run, counts, batches, no object left),
# run against a real PostgreSQL: each test creates
# a scratch database from schema.sql, seeds rows, runs the script with psql and reads the table
# back. Needs psql, createdb and dropdb on PATH and PGHOST, PGUSER set (pg-gate does this).
# Prints "PASS <name>" or "FAIL <name>" per test, details on "  #" lines, and exits 1 on any FAIL.
here=$(cd "$(dirname "$0")" && pwd)
script="$here/../dedupe-activity-log-records.sql"
schema="$here/schema.sql"
tmp=${TMPDIR:-/tmp}/dedupe-tests.$$
mkdir -p "$tmp" || exit 2
trap 'rm -rf "$tmp"' EXIT
total=0
failed=0
dbn=0
bad=

# ---- helpers -----------------------------------------------------------------------------
newdb() {
  dbn=$((dbn + 1))
  db="dedupe_t$dbn"
  dropdb --if-exists "$db" >/dev/null 2>&1
  createdb "$db" && psql -XqAt -v ON_ERROR_STOP=1 -d "$db" -f "$schema" >/dev/null \
    || { echo "FAIL setup of $db"; exit 2; }
  q "INSERT INTO users VALUES (1), (2)" >/dev/null
}
# q SQL: runs one statement, prints the rows. A failing statement is a failing test (marker file),
# so a typo in a helper query cannot pass by returning nothing.
q() {
  psql -XqAt -v ON_ERROR_STOP=1 -d "$db" -c "$1" || { echo "$1" >>"$tmp/qfail"; return 1; }
}
# run_script [psql options]: output (stdout and stderr) in $tmp/out, exit status in $rc
run_script() {
  timeout 120 psql -X -v ON_ERROR_STOP=1 -d "$db" "$@" -f "$script" >"$tmp/out" 2>&1
  rc=$?
}
expect() { # LABEL EXPECTED ACTUAL
  [ "$2" = "$3" ] || bad="$bad
  # $1: expected [$2], got [$3]"
}
out_has() { grep -q -- "$1" "$tmp/out"; }
count() { q "SELECT count(*) FROM activity_log_records${1:+ WHERE $1}"; }
ids() { q "SELECT coalesce(string_agg(id::text, ',' ORDER BY id), '') FROM activity_log_records WHERE $1"; }
ids_at() { # MODEL_ID POSITIONS: ids of the rows of a model_id at the given 1-based positions, by id
  q "SELECT coalesce(string_agg(id::text, ',' ORDER BY id), '') FROM (
       SELECT id, row_number() OVER (ORDER BY id) AS n FROM activity_log_records WHERE model_id = '$1') s
     WHERE n IN ($2)"
}
checksum() { # WHERE
  q "SELECT md5(coalesce(string_agg(t::text, '|' ORDER BY id), '')) FROM activity_log_records t WHERE $1"
}
E1="'a@x.test'"
ACT="'ENVIRONMENT_CREATED_OK'"
ASK="'ENVIRONMENT_ASK'"
# seed_at MODEL_ID TIMESTAMP...: one row per timestamp, ids in argument order; the other fields
# are the same on every row (user 1, a@x.test, COURSE, ENVIRONMENT_CREATED_OK).
seed_at() {
  _m=$1
  shift
  for _t in "$@"; do
    q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on)
       VALUES (1, $E1, 'COURSE', '$_m', $ACT, '$_t')" >/dev/null
  done
}
# seed COUNT FIRST_TS STEP USER_ID EMAIL MODEL_NAME MODEL_ID ACTION (SQL literals for the last five)
seed() {
  q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on)
     SELECT $4, $5, $6, $7, $8, '$2'::timestamp + g * '$3'::interval FROM generate_series(0, $1 - 1) g" >/dev/null
}
run_test() {
  total=$((total + 1))
  bad=
  rm -f "$tmp/qfail"
  "$1"
  [ ! -f "$tmp/qfail" ] || bad="$bad
  # a helper statement failed: $(head -c 200 "$tmp/qfail")"
  if [ -z "$bad" ]; then
    echo "PASS $1"
  else
    failed=$((failed + 1))
    echo "FAIL $1"
    echo "$bad"
  fi
}

# ---- tests -------------------------------------------------------------------------------

# Without apply=1 the script only counts.
dryRunIsTheDefaultAndDeletesNothing() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  seed 2 '2026-03-02 10:20:00' '1 second' 1 "$E1" "'COURSE'" "'dup2'" "$ACT"
  before=$(checksum "true")
  run_script
  expect "exit status" 0 "$rc"
  out_has 'rows_to_delete=4' || expect "output has rows_to_delete=4" present absent
  expect "table unchanged (md5 of all rows)" "$before" "$(checksum "true")"
}

applyReportsTheNumberOfDeletedRows() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  seed 2 '2026-03-02 10:20:00' '1 second' 1 "$E1" "'COURSE'" "'dup2'" "$ACT"
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  out_has 'rows_to_delete=4' || expect "output has rows_to_delete=4" present absent
  out_has 'deleted=4' || expect "output has deleted=4" present absent
  expect "rows left" 3 "$(count)"
}

aSecondRunDeletesNothing() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  run_script -v apply=1
  expect "rows left after the first run" 1 "$(count)"
  after=$(checksum "true")
  run_script -v apply=1
  expect "exit status of the second run" 0 "$rc"
  out_has 'rows_to_delete=0' || expect "second run output has rows_to_delete=0" present absent
  expect "table unchanged by the second run" "$after" "$(checksum "true")"
}

# 60 groups of 5, inserted round by round so the 5 rows of a group are 60 ids apart: every
# batch boundary cuts through many groups. Each batch is its own transaction (a trigger records
# the transaction id of every deleted row) and holds at most batch_size deletions.
batchesStayWithinBatchSizeAndGroupsAcrossBatchesAreReduced() {
  newdb
  q "CREATE TABLE tx_log (txid BIGINT)" >/dev/null
  q "CREATE FUNCTION log_tx() RETURNS trigger LANGUAGE plpgsql AS \$\$ BEGIN INSERT INTO tx_log VALUES (txid_current()); RETURN OLD; END \$\$" >/dev/null
  q "CREATE TRIGGER log_tx AFTER DELETE ON activity_log_records FOR EACH ROW EXECUTE FUNCTION log_tx()" >/dev/null
  q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on)
     SELECT 1, $E1, 'COURSE', 'g' || lpad(g::text, 2, '0'), $ACT,
            '2026-03-02 10:00:00'::timestamp + (r * 100 + g) * '10 milliseconds'::interval
     FROM generate_series(1, 5) r, generate_series(0, 59) g ORDER BY r, g" >/dev/null
  run_script -v batch_size=25 -v apply=1
  expect "exit status" 0 "$rc"
  expect "rows left, one per group" 60 "$(count)"
  expect "survivors are the first round (ids 1 to 60)" "1 60" "$(q "SELECT min(id) || ' ' || max(id) FROM activity_log_records")"
  expect "rows deleted" 240 "$(q "SELECT count(*) FROM tx_log")"
  expect "largest number of deletions in one transaction is within 25" 1 "$(q "SELECT (max(c) <= 25)::int FROM (SELECT count(*) AS c FROM tx_log GROUP BY txid) s")"
  expect "at least 10 transactions (240 / 25 rounded up)" 1 "$(q "SELECT (count(DISTINCT txid) >= 10)::int FROM tx_log")"
}

oneGroupLargerThanTheBatchIsFullyReduced() {
  newdb
  seed 40 '2026-03-02 10:00:00' '1 second' 1 "$E1" "'COURSE'" "'big40'" "$ACT"
  run_script -v batch_size=7 -v apply=1
  expect "exit status" 0 "$rc"
  expect "rows left" 1 "$(count)"
  out_has 'deleted=39' || expect "output has deleted=39" present absent
}

# One-off script: no table, function or other object stays in the database.
theScriptLeavesNoObjectBehind() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  objects="SELECT coalesce(string_agg(n.nspname || '.' || c.relname || ':' || c.relkind::text, ',' ORDER BY n.nspname, c.relname), '')
           FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
           WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND n.nspname NOT LIKE 'pg_temp%'"
  functions="SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname NOT IN ('pg_catalog', 'information_schema')"
  before_objects=$(q "$objects")
  before_functions=$(q "$functions")
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "relations before and after" "$before_objects" "$(q "$objects")"
  expect "functions before and after" "$before_functions" "$(q "$functions")"
}

# A batch size that is not a positive integer stops the script before it deletes anything.
aBadBatchSizeStopsTheScript() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  for size in 0 -3 abc; do
    run_script -v batch_size=$size -v apply=1
    [ "$rc" -ne 0 ] || expect "exit status with batch_size=$size" "non-zero" "$rc"
    expect "rows left with batch_size=$size" 5 "$(count)"
  done
}

for t in dryRunIsTheDefaultAndDeletesNothing applyReportsTheNumberOfDeletedRows aSecondRunDeletesNothing \
  batchesStayWithinBatchSizeAndGroupsAcrossBatchesAreReduced oneGroupLargerThanTheBatchIsFullyReduced \
  theScriptLeavesNoObjectBehind aBadBatchSizeStopsTheScript; do
  run_test "$t"
done
echo "dedupe batch tests: $total run, $failed failed"
[ "$failed" -eq 0 ]
