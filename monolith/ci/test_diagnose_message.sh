#!/usr/bin/env bash
# shellcheck disable=SC2329  # the helper is called through check
#
# `make diagnose` ends by naming the archive it fetched, and names the file the playbook
# really writes. The playbook run is stubbed through RUN, so there is no VM.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

fail=0
# $1 message, then the command whose success is the pass.
check() {
  local msg="$1"; shift
  if "$@"; then echo "ok   $msg"; else echo "FAIL $msg"; fail=1; fi
}
lacks() { ! grep -q "$1" <<<"$2"; }

: >"$WORK/env"

echo "== the Makefile and the playbook agree on the archive =="
archive="$(sed -n 's/^DIAGNOSE_ARCHIVE := //p' "$ROOT/Makefile")"
dest="$(sed -n 's#^ *dest: "{{ playbook_dir }}/\.\./\(.*\)"$#\1#p' "$ROOT/playbooks/fetch_install_check.yml")"
check "DIAGNOSE_ARCHIVE is set" [ -n "$archive" ]
check "the fetch dest ($dest) is DIAGNOSE_ARCHIVE ($archive)" [ "$dest" = "$archive" ]

echo "== a successful run names the file =="
out="$(cd "$ROOT" && make RUN=true ENV_FILE="$WORK/env" diagnose 2>&1)"; rc=$?
check "make diagnose exits 0" [ "$rc" = 0 ]
check "it prints the full archive path" grep -qF "Diagnostics saved to: $ROOT/$archive" <<<"$out"
check "it says to send the file privately" grep -q "privately" <<<"$out"

echo "== a failed run does not claim an archive =="
out="$(cd "$ROOT" && make RUN=false ENV_FILE="$WORK/env" diagnose 2>&1)"; rc=$?
check "make diagnose fails" [ "$rc" != 0 ]
check "it prints no archive path" lacks "Diagnostics saved" "$out"

if [ "$fail" -eq 0 ]; then
  echo "make diagnose gate: all cases pass"
else
  echo "make diagnose gate: FAILED"
fi
exit "$fail"
