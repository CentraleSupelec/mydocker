#!/bin/sh
# Tests of the rules of ../dedupe-activity-log-records.sql (which rows it deletes), run against a
# real PostgreSQL: each test creates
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

# The card's scenario: 5 identical in one hour, 2 identical in one hour, 3 identical spread over
# 3 hours, 5 rows differing in one field. Only the first group is reduced, to its lowest id.
cardScenarioReducesOnlyTheFiveGroup() {
  newdb
  seed 5 '2026-03-02 10:05:00' '1 second' 1 "$E1" "'COURSE'" "'dup5'" "$ACT"
  seed 2 '2026-03-02 10:20:00' '1 second' 1 "$E1" "'COURSE'" "'dup2'" "$ACT"
  seed 3 '2026-03-02 10:30:00' '1 hour' 1 "$E1" "'COURSE'" "'spread3'" "$ACT"
  q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on)
     SELECT 1, 'user' || g || '@x.test', 'COURSE', 'diff5', $ACT, '2026-03-02 10:40:00'::timestamp + g * '1 second'::interval
     FROM generate_series(0, 4) g" >/dev/null
  keep=$(q "SELECT min(id) FROM activity_log_records WHERE model_id = 'dup5'")
  expected=$(checksum "NOT (model_id = 'dup5' AND id > $keep)")
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "rows left" 11 "$(count)"
  expect "dup5 survivors" "$keep" "$(ids "model_id = 'dup5'")"
  expect "every other row unchanged (md5 of all rows)" "$expected" "$(checksum "true")"
}

# More than twice means three or more.
exactlyThreeIdenticalAreReduced() {
  newdb
  seed_at trio '2026-03-02 10:00:00.000100' '2026-03-02 10:20:00.500000' '2026-03-02 10:59:59.999999'
  keep=$(ids "model_id = 'trio'" | cut -d, -f1)
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "trio survivors" "$keep" "$(ids "model_id = 'trio'")"
}

# One row stays per group and it is the lowest id, not the earliest or latest timestamp.
theKeptRowIsTheLowestId() {
  newdb
  seed_at lowest '2026-03-02 10:50:00' '2026-03-02 10:10:00' '2026-03-02 10:30:00' '2026-03-02 10:20:00'
  keep=$(ids "model_id = 'lowest'" | cut -d, -f1)
  run_script -v apply=1
  expect "survivor" "$keep" "$(ids "model_id = 'lowest'")"
}

# Identical means every field but the id: rows that differ in one field are other rows.
identicalRowsOfAMixedHourAreReducedAndTheOthersStay() {
  newdb
  seed_at mixed '2026-03-02 10:01:00' '2026-03-02 10:02:00' '2026-03-02 10:03:00'
  q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on) VALUES
       (2, $E1, 'COURSE', 'mixed', $ACT, '2026-03-02 10:04:00'),
       (1, $E1, 'COURSE', 'mixed', $ASK, '2026-03-02 10:05:00'),
       (1, $E1, NULL, 'mixed', $ACT, '2026-03-02 10:06:00'),
       (1, 'b@x.test', 'COURSE', 'mixed', $ACT, '2026-03-02 10:07:00'),
       (1, $E1, 'COURSE', 'other', $ACT, '2026-03-02 10:08:00')" >/dev/null
  keep=$(ids "model_id = 'mixed'" | cut -d, -f1)
  others=$(ids "model_id = 'mixed' AND id > $keep + 2")
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "rows left" 6 "$(count)"
  expect "the four differing rows stay" "$others" "$(ids "model_id = 'mixed' AND id > $keep + 2")"
  expect "the identical trio is one row" "$keep" "$(ids "model_id = 'mixed' AND id <= $keep + 2")"
}

# A NULL equals a NULL, and does not equal an empty string.
nullFieldsCountAsEqual() {
  newdb
  seed 4 '2026-03-02 10:00:00' '1 second' NULL "$E1" NULL NULL "'USER_LOGIN_LTI'"
  seed 2 '2026-03-02 10:10:00' '1 second' 1 "$E1" "'COURSE'" NULL "$ACT"
  seed 2 '2026-03-02 10:20:00' '1 second' 1 "$E1" "'COURSE'" "''" "$ACT"
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "four NULL rows are one, 2 + 2 stay" 5 "$(count)"
  expect "NULL group" 1 "$(count "action = 'USER_LOGIN_LTI'")"
}

# The hour is the clock hour of created_on, not a sliding window.
theHourIsAClockHourNotASlidingWindow() {
  newdb
  seed_at hourA '2026-03-02 10:58:00' '2026-03-02 10:59:59.900000' '2026-03-02 11:00:00'
  seed_at hourB '2026-03-02 10:59:59' '2026-03-02 11:00:00' '2026-03-02 11:00:01' '2026-03-02 11:59:59.999999'
  keepB=$(ids_at hourB "1,2")
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "2 + 1 across the boundary: all three stay" 3 "$(count "model_id = 'hourA'")"
  expect "hourB: the 10h row and the first of the three 11h rows stay" "$keepB" "$(ids "model_id = 'hourB'")"
}

# A row with no created_on cannot be said to be in an hour: never deleted.
rowsWithoutATimestampAreNeverDeleted() {
  newdb
  q "INSERT INTO activity_log_records (user_id, user_email, model_name, model_id, action, created_on)
     SELECT 1, $E1, 'COURSE', 'notime', $ACT, NULL FROM generate_series(1, 5)" >/dev/null
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "rows left" 5 "$(count)"
}

# A foreign key added by hand or by a later changelog is found at run time: referenced rows are
# never deleted and the script does not fail on the key.
referencedRowsAreNeverDeleted() {
  newdb
  seed_at ref5 '2026-03-02 10:01:00' '2026-03-02 10:02:00' '2026-03-02 10:03:00' '2026-03-02 10:04:00' '2026-03-02 10:05:00'
  q "CREATE TABLE refs (log_id BIGINT REFERENCES activity_log_records (id))" >/dev/null
  q "INSERT INTO refs SELECT id FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM activity_log_records) s WHERE n IN (3, 5)" >/dev/null
  expected=$(ids_at ref5 "1,3,5")
  run_script -v apply=1
  expect "exit status (no foreign key error)" 0 "$rc"
  expect "lowest id and the two referenced rows stay" "$expected" "$(ids "model_id = 'ref5'")"
}

referencedRowsStayWhateverTheirPosition() {
  newdb
  seed_at refP '2026-03-02 10:01:00' '2026-03-02 10:02:00' '2026-03-02 10:03:00' '2026-03-02 10:04:00'
  seed_at refQ '2026-03-02 10:11:00' '2026-03-02 10:12:00' '2026-03-02 10:13:00' '2026-03-02 10:14:00'
  q "CREATE TABLE refs (log_id BIGINT REFERENCES activity_log_records (id))" >/dev/null
  q "INSERT INTO refs SELECT id FROM activity_log_records WHERE model_id = 'refQ'" >/dev/null
  q "INSERT INTO refs SELECT min(id) FROM activity_log_records WHERE model_id = 'refP'" >/dev/null
  keepP=$(ids_at refP "1")
  allQ=$(ids "model_id = 'refQ'")
  run_script -v apply=1
  expect "exit status" 0 "$rc"
  expect "refP: its referenced lowest row is the only survivor" "$keepP" "$(ids "model_id = 'refP'")"
  expect "refQ: every row referenced, none deleted" "$allQ" "$(ids "model_id = 'refQ'")"
}

for t in cardScenarioReducesOnlyTheFiveGroup exactlyThreeIdenticalAreReduced theKeptRowIsTheLowestId \
  identicalRowsOfAMixedHourAreReducedAndTheOthersStay nullFieldsCountAsEqual \
  theHourIsAClockHourNotASlidingWindow rowsWithoutATimestampAreNeverDeleted \
  referencedRowsAreNeverDeleted referencedRowsStayWhateverTheirPosition; do
  run_test "$t"
done
echo "dedupe rule tests: $total run, $failed failed"
[ "$failed" -eq 0 ]
