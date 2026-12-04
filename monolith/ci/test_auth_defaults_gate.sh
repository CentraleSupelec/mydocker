#!/usr/bin/env bash
# Exercise how the shipped authentication defaults are resolved, rather than how they are
# declared. check_secret_policy_parity.py compares the declarations; it cannot see a
# consumer that quietly re-introduces its own fallback, which is the defect this guards:
# an unconditional `-e enable_keycloak=${ENABLE_KEYCLOAK:-false}` in the wrapper, and a
# `${ENABLE_KEYCLOAK:-false}` in `make preflight`, each overrode the shipped default and
# produced an OIDC install with no Keycloak behind it and no check that said so.
#
# `make preflight` is driven here with stub dig/nc/curl, so there is no network and no VM.
set -uo pipefail

# Every variable the fixtures below control has to come from the fixture and nowhere else.
# An exported ENABLE_KEYCLOAK or AUTH_MODE in the caller's shell reaches make and is what
# the "unset" cases would then be measuring, so they would pass while proving nothing - and
# a developer who exported one to test an install by hand would see the gate fail for a
# reason that has nothing to do with the tree.
unset ENABLE_KEYCLOAK AUTH_MODE VM_IP BASE_DOMAIN INSTANCE_NAME USE_LETSENCRYPT \
      KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD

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

# $1 case name, $2 the ENABLE_KEYCLOAK line to write (empty string writes none),
# $3 "on" or "off" for what the resolution must come out as.
run_case() {
  local name="$1" line="$2" want="$3"
  local env_file="$WORK/env.$name"
  {
    echo "VM_IP=203.0.113.10"
    echo "BASE_DOMAIN=example.org"
    echo "INSTANCE_NAME=mydocker"
    echo "USE_LETSENCRYPT=false"
    echo "KEYCLOAK_ADMIN_PASSWORD=short"
    echo "KEYCLOAK_DB_PASSWORD=keycloakpass"
    [ -n "$line" ] && echo "$line"
  } >"$env_file"

  local out rc
  out="$(cd "$ROOT" && PATH="$WORK/bin:$PATH" make ENV_FILE="$env_file" preflight 2>&1)"
  rc=$?

  # An assertion that reads "the Keycloak name is absent" is also satisfied by make dying
  # before it got there, so the run has to be shown to have reached its own verdict. With
  # these stubs everything else passes, so the verdict is decided by the deliberately short
  # KEYCLOAK_ADMIN_PASSWORD: enforced when Keycloak is on, skipped when it is off.
  # rc 2, not 1: the recipe exits 1 and make reports its own failure as 2.
  local want_rc=0 want_verdict="PREFLIGHT OK"
  if [ "$want" = "on" ]; then want_rc=2; want_verdict="PREFLIGHT FAILED"; fi
  if [ "$rc" = "$want_rc" ] && grep -q "$want_verdict" <<<"$out"; then
    echo "ok   $name: preflight ran to '$want_verdict' (rc=$rc)"
  else
    echo "FAIL $name: preflight ended rc=$rc without '$want_verdict'"
    fail=1
  fi

  local dns_checked=off password_checked=off
  grep -q "mydocker-keycloak.example.org" <<<"$out" && dns_checked=on
  grep -q "KEYCLOAK_ADMIN_PASSWORD is shorter than 12 characters" <<<"$out" && password_checked=on

  for what in "keycloak DNS name:$dns_checked" "keycloak password rules:$password_checked"; do
    if [ "${what##*:}" = "$want" ]; then
      echo "ok   $name: ${what%:*} $want"
    else
      echo "FAIL $name: ${what%:*} is ${what##*:}, expected $want"
      fail=1
    fi
  done
}

echo "== make preflight resolves ENABLE_KEYCLOAK =="
# Unset and blank must both land on the shipped default. Blank is the dangerous one: an
# operator who copies .env.example and empties a value gets an empty string, and
# ${VAR:-default} treats it as unset while [ "$VAR" = "true" ] does not.
run_case unset ""                     on
run_case blank "ENABLE_KEYCLOAK="     on
run_case true  "ENABLE_KEYCLOAK=true" on
run_case false "ENABLE_KEYCLOAK=false" off

# $1 case name, $2 the AUTH_MODE line to write (empty writes none), $3 expected provider.
run_auth_case() {
  local name="$1" line="$2" want="$3"
  local env_file="$WORK/env.auth.$name"
  {
    echo "VM_IP=203.0.113.10"
    echo "BASE_DOMAIN=example.org"
    echo "INSTANCE_NAME=mydocker"
    [ -n "$line" ] && echo "$line"
  } >"$env_file"

  local out got rc
  out="$(cd "$ROOT" && make ENV_FILE="$env_file" urls 2>&1)"
  rc=$?
  if [ "$rc" != "0" ]; then
    echo "FAIL $name: make urls exited $rc"
    fail=1
    return
  fi
  if grep -q "mydocker-keycloak.example.org" <<<"$out"; then got=keycloak
  elif grep -q "mydocker-cas.example.org/cas/login" <<<"$out"; then got=cas
  else got=neither; fi

  if [ "$got" = "$want" ]; then
    echo "ok   $name: make urls points at $want"
  else
    echo "FAIL $name: make urls points at $got, expected $want"
    fail=1
  fi
}

echo "== make urls resolves AUTH_MODE =="
run_auth_case unset ""              keycloak
run_auth_case blank "AUTH_MODE="    keycloak
run_auth_case oidc  "AUTH_MODE=oidc" keycloak
run_auth_case cas   "AUTH_MODE=cas"  cas

echo "== the Makefile reads its defaults out of group_vars, it does not repeat them =="
# Proved by swapping the file it reads, not by looking at how the line is written: a
# hardcoded `AUTH_MODE_DEFAULT := cas # $(GROUP_VARS)` satisfies any regex and fails here.
FIXTURE="$WORK/group_vars_cas.yml"
sed -e 's/^auth_mode: .*/auth_mode: "cas"/' -e 's/^enable_keycloak: .*/enable_keycloak: false/' \
  "$ROOT/inventory/group_vars/all.yml" >"$FIXTURE"
{
  echo "VM_IP=203.0.113.10"
  echo "BASE_DOMAIN=example.org"
  echo "INSTANCE_NAME=mydocker"
  echo "USE_LETSENCRYPT=false"
} >"$WORK/env.fixture"

out="$(cd "$ROOT" && make GROUP_VARS="$FIXTURE" ENV_FILE="$WORK/env.fixture" urls 2>&1)"
rc=$?
if [ "$rc" = "0" ] && grep -q "mydocker-cas.example.org/cas/login" <<<"$out"; then
  echo "ok   AUTH_MODE_DEFAULT follows group_vars"
else
  echo "FAIL AUTH_MODE_DEFAULT did not follow a group_vars file shipping cas"
  fail=1
fi

out="$(cd "$ROOT" && PATH="$WORK/bin:$PATH" make GROUP_VARS="$FIXTURE" ENV_FILE="$WORK/env.fixture" preflight 2>&1)"
rc=$?
if [ "$rc" = "0" ] && grep -q "PREFLIGHT OK" <<<"$out" &&
   ! grep -q "mydocker-keycloak.example.org" <<<"$out"; then
  echo "ok   ENABLE_KEYCLOAK_DEFAULT follows group_vars"
else
  echo "FAIL ENABLE_KEYCLOAK_DEFAULT did not follow a group_vars file shipping false (rc=$rc)"
  fail=1
fi

echo "== the wrapper leaves the decision to the playbook =="
# deploy_keycloak.yml ends its own play when enable_keycloak is false, so the wrapper must
# call it unconditionally. A shell-side condition here is the split brain all over again.
if grep -qE 'ENABLE_KEYCLOAK.*\]?\s*=\s*"?true"?.*then' "$ROOT/scripts/run_ansible.sh"; then
  echo "FAIL run_ansible.sh decides on Keycloak itself instead of running the playbook"
  fail=1
else
  echo "ok   run_ansible.sh has no Keycloak condition of its own"
fi
if grep -q '^run_playbook playbooks/deploy_keycloak.yml$' "$ROOT/scripts/run_ansible.sh"; then
  echo "ok   run_ansible.sh runs deploy_keycloak.yml unconditionally"
else
  echo "FAIL run_ansible.sh does not run deploy_keycloak.yml unconditionally"
  fail=1
fi
# The action is what matters, not the task name: a guard whose `meta: end_play` is gone
# still matches a name-and-condition grep while the play runs on regardless. Read with awk
# rather than a YAML parser so the gate needs nothing installed.
first_task="$(awk '
  /^  tasks:/            { in_tasks = 1; next }
  in_tasks && /^    - /  { seen++; if (seen > 1) exit }
  in_tasks && seen == 1  { print }
' "$ROOT/playbooks/deploy_keycloak.yml")"
if grep -q 'meta: end_play' <<<"$first_task" &&
   grep -qE 'when: not \(enable_keycloak \| bool\)' <<<"$first_task"; then
  echo "ok   deploy_keycloak.yml first task is meta: end_play when enable_keycloak is false"
else
  echo "FAIL deploy_keycloak.yml lost the guard the wrapper now relies on"
  fail=1
fi

if [ "$fail" -eq 0 ]; then
  echo "auth defaults gate: all cases pass"
else
  echo "auth defaults gate: FAILED"
fi
exit "$fail"
