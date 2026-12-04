#!/usr/bin/env bash
# Idempotent post-deploy priming, one command (INSTALL_SIMPLIFICATION_PLAN §5).
# Wraps prime_environment.yml (which imports prime_cas_keycloak_back + prime_harbor_and_caddy)
# with the same .env-driven connection contract as run_ansible.sh:
#
#   cp .env.example .env  &&  edit .env  &&  ./scripts/prime.sh
#
# Creates CAS/Keycloak users + backend admin, and (if ENABLE_HARBOR) the Harbor project/robot.
# Re-runnable: the underlying playbooks create-if-absent.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -f .env ]; then
  echo "Loading config from .env"
  set -a; . ./.env; set +a
fi

ANSIBLE_USER=${ANSIBLE_USER:-ubuntu}
OPTS="-i inventory/monolith.yml -l mydocker -b -e ansible_user=${ANSIBLE_USER}"
[ -n "${VM_IP:-}" ]            && OPTS="$OPTS -e ansible_host=${VM_IP}"
[ -n "${ENABLE_HARBOR:-}" ]   && OPTS="$OPTS -e enable_harbor=${ENABLE_HARBOR}"
[ -n "${ENABLE_KEYCLOAK:-}" ] && OPTS="$OPTS -e enable_keycloak=${ENABLE_KEYCLOAK}"

# Secrets via a 0600 vars file, never on the command line (mirrors run_ansible.sh).
if [ -n "${SSH_PASS:-}" ] || [ -n "${BECOME_PASS:-}" ]; then
  secrets_file=$(mktemp)
  chmod 600 "$secrets_file"
  trap 'rm -f "$secrets_file"' EXIT
  [ -n "${SSH_PASS:-}" ]    && printf 'ansible_ssh_pass: "%s"\n' "$SSH_PASS"       >> "$secrets_file"
  [ -n "${BECOME_PASS:-}" ] && printf 'ansible_become_pass: "%s"\n' "$BECOME_PASS" >> "$secrets_file"
  OPTS="$OPTS -e @$secrets_file"
fi

if [ "${INSECURE_SSH:-false}" = "true" ]; then
  export ANSIBLE_SSH_COMMON_ARGS='-o StrictHostKeyChecking=no'
fi

echo "Priming MyDocker (CAS/Keycloak users, backend admin, Harbor project/robot if enabled)..."
# shellcheck disable=SC2086
ansible-playbook $OPTS playbooks/prime_environment.yml "$@"
