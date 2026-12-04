#!/usr/bin/env bash
# Exercise the two first-deploy gates that a placeholder setting and a mid-migration restart
# got past on a real install:
#   - `make preflight` refuses an example.* LETSENCRYPT_EMAIL, in any letter case. Let's
#     Encrypt refuses those domains, so the install never gets a certificate and the backend
#     dies on its OIDC discovery call, far from the cause.
#   - the backend force-restart in deploy_mydocker_stack.yml restarts only once Postgres
#     confirms the Liquibase lock is free, or confirms the lock table does not exist yet. A
#     query that fails is not a free lock: restarting then killed a first migration and left
#     the lock held and a changeset applied but unrecorded.
#
# The restart script is read out of the playbook and run with a stub docker, so there is no
# network, no VM and no Ansible.
set -uo pipefail

unset ENABLE_KEYCLOAK AUTH_MODE VM_IP BASE_DOMAIN INSTANCE_NAME USE_LETSENCRYPT \
      LETSENCRYPT_EMAIL LETSENCRYPT_STAGING KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/bin"
cat >"$WORK/bin/dig" <<'STUB'
#!/bin/sh
echo 203.0.113.10
STUB
cat >"$WORK/bin/nc" <<'STUB'
#!/bin/sh
exit 0
STUB
cat >"$WORK/bin/curl" <<'STUB'
#!/bin/sh
exit 7
STUB
chmod +x "$WORK/bin/dig" "$WORK/bin/nc" "$WORK/bin/curl"

fail=0

# $1 the LETSENCRYPT_EMAIL value, $2 "refused" or "accepted".
run_email_case() {
  local email="$1" want="$2"
  local env_file="$WORK/env.email"
  {
    echo "VM_IP=203.0.113.10"
    echo "BASE_DOMAIN=203-0-113-10.sslip.io"
    echo "INSTANCE_NAME=mydocker"
    echo "USE_LETSENCRYPT=true"
    echo "LETSENCRYPT_EMAIL=$email"
    echo "ENABLE_KEYCLOAK=false"
  } >"$env_file"

  local out got=accepted
  out="$(cd "$ROOT" && PATH="$WORK/bin:$PATH" make ENV_FILE="$env_file" preflight 2>&1)"
  grep -q "ERROR    LETSENCRYPT_EMAIL=" <<<"$out" && got=refused
  # The "accepted" verdict is also what a preflight that died early would show, so require
  # the line that says the address was read.
  if [ "$got" = "accepted" ] && ! grep -q "ok       LETSENCRYPT_EMAIL=$email" <<<"$out"; then
    got="not checked"
  fi
  if [ "$got" = "$want" ]; then
    echo "ok   preflight: $email $want"
  else
    echo "FAIL preflight: $email $got, expected $want"
    fail=1
  fi
}

echo "== make preflight refuses example.* contact addresses =="
run_email_case paul@example.com       refused
run_email_case paul@EXAMPLE.COM       refused
run_email_case Paul@Example.Org       refused
run_email_case paul@example.net       refused
run_email_case teacher@university.fr  accepted
run_email_case paul@example.company.fr accepted

echo "== the backend force-restart waits for a confirmed free Liquibase lock =="
SCRIPT="$WORK/force_restart.sh"
awk '
  /- name: force-restart backend service/  { found = 1; next }
  found && /ansible.builtin.shell: \|/      { body = 1; next }
  body && /^      [a-z_]+:/                 { exit }
  body                                      { sub(/^        /, ""); print }
' "$ROOT/playbooks/deploy_mydocker_stack.yml" >"$SCRIPT"
if ! grep -q "docker service update --force mydocker_backend" "$SCRIPT"; then
  echo "FAIL could not read the force-restart script out of the playbook"
  exit 1
fi

# The stub answers per scenario. Polls are counted on `docker ps`, once per loop turn.
mkdir -p "$WORK/dbin"
cat >"$WORK/dbin/docker" <<'STUB'
#!/usr/bin/env bash
n=$(cat "$STATE/polls" 2>/dev/null || echo 0)
case "$1" in
  ps)
    n=$((n + 1)); echo "$n" >"$STATE/polls"
    case "$SCENARIO" in
      ps-fails) exit 1 ;;
      no-container-then-free) [ "$n" -le 2 ] || echo cid1 ;;
      *) echo cid1 ;;
    esac ;;
  exec)
    sql="${*: -1}"
    case "$SCENARIO" in
      query-fails) exit 2 ;;
      no-table) case "$sql" in *to_regclass*) echo f ;; *) exit 2 ;; esac ;;
      held-forever) echo t ;;
      held-then-free) case "$sql" in *to_regclass*) echo t ;; *) [ "$n" -le 2 ] && echo t || echo f ;; esac ;;
      *) case "$sql" in *to_regclass*) echo t ;; *) echo f ;; esac ;;
    esac ;;
  service) echo "RESTARTED" ;;
esac
STUB
cat >"$WORK/dbin/sleep" <<'STUB'
#!/bin/sh
exit 0
STUB
chmod +x "$WORK/dbin/docker" "$WORK/dbin/sleep"

# $1 scenario, $2 "restart" or "refuse", $3 text the refusal must carry (refuse only).
run_restart_case() {
  local scenario="$1" want="$2" text="${3:-}"
  local state="$WORK/state.$scenario" out rc got
  mkdir -p "$state"
  out="$(SCENARIO="$scenario" STATE="$state" PG_USER=mydocker PG_DB=mydocker \
    PATH="$WORK/dbin:$PATH" bash "$SCRIPT" 2>&1)"
  rc=$?
  if [ "$rc" = "0" ] && grep -q RESTARTED <<<"$out"; then got=restart
  elif [ "$rc" != "0" ] && ! grep -q RESTARTED <<<"$out"; then got=refuse
  else got="rc=$rc with restart=$(grep -c RESTARTED <<<"$out")"; fi
  if [ "$got" = "$want" ] && { [ -z "$text" ] || grep -q "$text" <<<"$out"; }; then
    echo "ok   force-restart: $scenario -> $want"
  else
    echo "FAIL force-restart: $scenario -> $got, expected $want${text:+ with \"$text\"}"
    fail=1
  fi
}

run_restart_case free                   restart
run_restart_case no-table               restart
run_restart_case held-then-free         restart
run_restart_case no-container-then-free restart
run_restart_case held-forever           refuse "lock is stale"
run_restart_case query-fails            refuse "Could not read the Liquibase lock"
run_restart_case ps-fails               refuse "Could not read the Liquibase lock"

if [ "$fail" -eq 0 ]; then
  echo "first deploy gates: all cases pass"
else
  echo "first deploy gates: FAILED"
fi
exit "$fail"
