#!/usr/bin/env bash
# shellcheck disable=SC2329  # the helpers are called through check
#
# `make init` writes a new .env with random passwords and never touches an existing one.
# The second half is the one that matters on a live host: both database passwords are fixed
# at the first install, so an init that rewrote them would stop the next deploy.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

SECRETS="KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD POSTGRES_PASSWORD"
SECRETS_RE="^($(tr ' ' '|' <<<"$SECRETS"))="
fail=0
# $1 message, then the command whose success is the pass.
check() {
  local msg="$1"; shift
  if "$@"; then echo "ok   $msg"; else echo "FAIL $msg"; fail=1; fi
}
absent() { local f; for f in "$@"; do [ ! -e "$f" ] || return 1; done; }
owner_only() { [ "$(find "$1" -perm 600 | wc -l | tr -d ' ')" = 1 ]; }
lacks() { ! grep -q "$1" <<<"$2"; }
distinct() { [ "$(printf '%s\n' "$@" | sort -u | wc -l | tr -d ' ')" = "$#" ]; }

echo "== a new .env gets random passwords =="
env_file="$WORK/env"
out="$(cd "$ROOT" && make ENV_FILE="$env_file" init 2>&1)"; rc=$?
check "make init exits 0" [ "$rc" = 0 ]
check "make init created the file" [ -f "$env_file" ]
check "no temporary file left" absent "$env_file.tmp" "$env_file.tmp.new"
check "the file is readable by its owner only" owner_only "$env_file"
check "make init tells the operator to keep the file" grep -q "Keep this file" <<<"$out"

values=()
for v in $SECRETS; do
  check "$v is 32 letters and digits" grep -qE "^$v=[A-Za-z0-9]{32}$" "$env_file"
  values+=("$(grep "^$v=" "$env_file" | cut -d= -f2)")
done
check "the three passwords differ" distinct "${values[@]}"

# Everything else is the template, line for line.
grep -vE "$SECRETS_RE" "$env_file" >"$WORK/got"
grep -vE "$SECRETS_RE" "$ROOT/.env.example" >"$WORK/want"
check "every other line matches .env.example" cmp -s "$WORK/got" "$WORK/want"

echo "== an existing .env is left alone =="
cp "$env_file" "$WORK/before"
out="$(cd "$ROOT" && make ENV_FILE="$env_file" init 2>&1)"; rc=$?
check "a second make init exits 0" [ "$rc" = 0 ]
check "the file is byte-identical after a second make init" cmp -s "$env_file" "$WORK/before"
check "make init says it left the file alone" grep -q "already exists" <<<"$out"

echo "== a template without one of the passwords is refused =="
# A renamed variable in .env.example would otherwise ship a .env still holding the old
# placeholder, with init reporting random passwords.
mkdir -p "$WORK/tree/inventory/group_vars"
cp "$ROOT/Makefile" "$WORK/tree/"
cp "$ROOT/inventory/group_vars/all.yml" "$WORK/tree/inventory/group_vars/"
grep -v '^POSTGRES_PASSWORD=' "$ROOT/.env.example" >"$WORK/tree/.env.example"
out="$(cd "$WORK/tree" && make ENV_FILE="$WORK/tree/.env" init 2>&1)"; rc=$?
check "make init fails" [ "$rc" != 0 ]
check "make init names the missing variable" grep -q "could not set POSTGRES_PASSWORD" <<<"$out"
check "no .env and no temporary file left" absent "$WORK/tree/.env" "$WORK/tree/.env.tmp"

echo "== a failed final rename is reported as a failure =="
# The temporary file holds the passwords, so a failure must remove it, and init must not
# print "Created" for a file that does not exist. The stub fails only the last mv, the one
# onto the .env itself; the per-variable renames onto the .tmp file go through.
mkdir -p "$WORK/bin"
cat >"$WORK/bin/mv" <<'STUB'
#!/bin/sh
for last; do :; done
case "$last" in *.tmp) exec /bin/mv "$@" ;; esac
exit 1
STUB
chmod +x "$WORK/bin/mv"
env_file="$WORK/env.rename"
out="$(cd "$ROOT" && PATH="$WORK/bin:$PATH" make ENV_FILE="$env_file" init 2>&1)"; rc=$?
check "make init fails" [ "$rc" != 0 ]
check "make init says it could not create the file" grep -q "could not create" <<<"$out"
check "make init does not claim it created the file" lacks "Created" "$out"
check "no .env and no temporary file left" absent "$env_file" "$env_file.tmp" "$env_file.tmp.new"

if [ "$fail" -eq 0 ]; then
  echo "make init gate: all cases pass"
else
  echo "make init gate: FAILED"
fi
exit "$fail"
