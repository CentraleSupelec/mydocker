#!/usr/bin/env bash
set -e

# Load the operator config contract if present. Copy .env.example -> .env and edit.
# `set -a` exports every assignment so the ${VAR:-default} fallbacks below see them,
# and so they reach ansible via the env lookups in inventory/host_vars.
if [ -f .env ]; then
  echo "Loading config from .env"
  set -a; . ./.env; set +a
fi

# to automate
# export SSH_PASS=ubuntu         # used when USE_SSH_KEY is false
# export BECOME_PASS=ubuntu
# set USE_SSH_KEY=true to use key authentication instead of password
# the key will be generated in assets/ if missing
export USE_SSH_KEY=${USE_SSH_KEY:-false}
# Preserve caller-supplied credentials. Do NOT clobber: an empty value falls back
# to an interactive prompt (-k / -K), never a hardcoded default.
export SSH_PASS=${SSH_PASS:-}
export BECOME_PASS=${BECOME_PASS:-}

# path to generated ssh keypair
SSH_KEY_NAME=${SSH_KEY_NAME:-id_rsa}
SSH_KEY_PATH="$(pwd)/assets/$SSH_KEY_NAME"


# create/activate virtualenv
# Without python3-venv (Debian/Ubuntu), `python3 -m venv` fails half way and leaves a .venv
# with no bin/activate. The next run reused it and died with ".venv/bin/activate: No such
# file", which nothing in the docs explained. A .venv missing either file is rebuilt, and a
# failed build is removed so the retry after installing the package starts clean.
# Every path here is relative to the installer folder (.env, requirements.txt, .venv), and the
# cleanup below deletes .venv: run anywhere else, it would touch another folder's .venv.
if [ ! -f Makefile ] || [ ! -d playbooks ]; then
  echo "ERROR: run this from the installer folder (the one with the Makefile)." >&2
  exit 1
fi
envdir=".venv"
# Unfinished: no activate, no pip, or a python that no longer runs (e.g. after a Python upgrade).
if [ -d "$envdir" ] && { [ ! -f "$envdir/bin/activate" ] || [ ! -x "$envdir/bin/pip" ] \
    || ! "$envdir/bin/python" -c '' >/dev/null 2>&1; }; then
  echo "Removing an unfinished $envdir left by an earlier failed run."
  rm -rf "$envdir"
fi
# ansible-core does not run on python 3.15 yet (dataclasses._is_type removed)
if [ -z "${PYTHON:-}" ]; then
  for candidate in python3.13 python3.12 python3.11 python3; do
    if command -v "$candidate" >/dev/null 2>&1; then PYTHON="$candidate"; break; fi
  done
fi
if [ ! -d "$envdir" ] && ! "$PYTHON" -m venv "$envdir"; then
  rm -rf "$envdir"
  echo "" >&2
  echo "ERROR: could not create the Python environment ($envdir) with $PYTHON on this computer." >&2
  echo "On Ubuntu or Debian, install python3-venv, then run the same make command again:" >&2
  echo "  sudo apt install python3-venv" >&2
  exit 1
fi
source "$envdir/bin/activate"

# if ssh key auth requested, ensure keypair exists
if [ "$USE_SSH_KEY" = "true" ]; then
  bash "$(dirname "$0")/generate_ssh_key.sh" "$SSH_KEY_NAME"
  # unset password to avoid accidental use
  SSH_PASS=
fi

pip install --upgrade pip
pip install -r requirements.txt

# Pinned Ansible collections (P0-3: playbooks use collection-supplied modules; a clean
# controller has no other way to get them). The decisions live in the script, which
# ci/test_collections_gate.sh drives directly.
bash "$(dirname "$0")/install_collections.sh" requirements.yml

# Parse optional wrapper flags so non-expert users can run things like:
#   ./scripts/run_ansible.sh --check playbooks/prime_environment.yml
# Everything starting with '-' before the playbook path will be forwarded to ansible-playbook.
EXTRA_ANSIBLE_FLAGS=""
PLAYBOOK_ARG=""
# The --start-at-task value is kept as one word here, from the original arguments, for the
# clone-entry check below. EXTRA_ANSIBLE_FLAGS is a plain string and is split on spaces when
# it is forwarded, so a task name with spaces cannot be read back out of it: "clone or update
# MyDocker repo" came back as "clone" and matched nothing.
flag_start=""
while [[ "$#" -gt 0 ]]; do
  case "$1" in
    # Flags that take a SEPARATE value must swallow it too. Without this, the value
    # of `-e create_back_admin=true` did not start with '-', so it was taken as the
    # playbook path and the real playbook argument was silently ignored — i.e.
    # `run_ansible.sh -e k=v playbooks/x.yml` ran the wrong thing.
    -e|--extra-vars|-l|--limit|-t|--tags|--skip-tags|--start-at-task)
      [ "$1" = "--start-at-task" ] && flag_start="${2:-}"
      EXTRA_ANSIBLE_FLAGS="$EXTRA_ANSIBLE_FLAGS $1 $2"
      shift 2
      ;;
    --start-at-task=*)
      flag_start="${1#--start-at-task=}"
      EXTRA_ANSIBLE_FLAGS="$EXTRA_ANSIBLE_FLAGS $1"
      shift
      ;;
    -*)
      EXTRA_ANSIBLE_FLAGS="$EXTRA_ANSIBLE_FLAGS $1"
      shift
      ;;
    *)
      PLAYBOOK_ARG="$1"
      shift
      break
      ;;
  esac
done

# Anything left after the playbook path is forwarded too. Without this, the natural
# `run_ansible.sh playbooks/certificates.yml -e letsencrypt_staging=true` dropped the flag
# without a word and ran the production path, which is how it was found: the staging guard
# refused a run the operator believed was staging.
if [ "$#" -gt 0 ]; then
  EXTRA_ANSIBLE_FLAGS="$EXTRA_ANSIBLE_FLAGS $*"
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --start-at-task) flag_start="${2:-}" ;;
      --start-at-task=*) flag_start="${1#--start-at-task=}" ;;
    esac
    shift
  done
fi

# Refuse a deploy_mydocker_stack.yml start point that skips the checks at the top of the play but
# still reaches its clone task. On a host whose docker-api was staged, such a run clones over the
# staged tree without the refusal and the cleanup that come before the clone. No documented flow
# starts there: start from the top, or past the clone ("patch backend entrypoint for production
# run" is the staged resume). --list-tasks ignores --start-at-task, so the order is read in full,
# and the start is matched the way Ansible matches it: exact name, else glob.
check_stack_start() {
  local start="$1" names n i=0 start_i="" clone_i=""
  [ -n "$start" ] || return 0
  names=$(ansible-playbook -i inventory/monolith.yml playbooks/deploy_mydocker_stack.yml \
    --list-tasks 2>/dev/null | sed -n 's/^      \(.*\)	TAGS: .*$/\1/p')
  while IFS= read -r n; do
    i=$((i + 1))
    [ -z "$clone_i" ] && [ "$n" = "clone or update MyDocker repo" ] && clone_i=$i
    # shellcheck disable=SC2053  # glob match on purpose, as Ansible does
    [ -z "$start_i" ] && { [ "$n" = "$start" ] || [[ $n == $start ]]; } && start_i=$i
  done <<< "$names"
  if [ -z "$clone_i" ]; then
    echo "ERROR: cannot find the clone task in deploy_mydocker_stack.yml; refusing --start-at-task \"$start\"."
    exit 1
  fi
  if [ -n "$start_i" ] && [ "$start_i" -gt 1 ] && [ "$start_i" -le "$clone_i" ]; then
    echo "ERROR: --start-at-task \"$start\" enters deploy_mydocker_stack.yml at or before its clone"
    echo "task but after the checks that guard a staged docker-api. Start from the top, or past"
    echo "the clone (for a staged docker-api: \"patch backend entrypoint for production run\")."
    exit 1
  fi
}
if [ -z "$PLAYBOOK_ARG" ] || [ "$PLAYBOOK_ARG" = "playbooks/deploy_mydocker_stack.yml" ]; then
  check_stack_start "${START_AT_TASK:-}"
  [ "$PLAYBOOK_ARG" = "playbooks/deploy_mydocker_stack.yml" ] && check_stack_start "$flag_start"
fi

# run playbooks sequentially
# allow password prompt if no SSH key is present (-k); disable host-key checking via env var
# honor ANSIBLE_USER env var (or fallback to ubuntu)
ANSIBLE_USER=${ANSIBLE_USER:-${ssh_user:-ubuntu}}
BASE_OPTS="-i inventory/monolith.yml -e ansible_user=${ANSIBLE_USER}"

# Site/config-contract overrides (from .env). Each is injected only when set, so an
# unset value leaves the inventory/group_vars default in place. VM_IP overrides the
# inventory placeholder; a run with neither VM_IP nor an edited inventory fails fast.
if [ -n "${VM_IP:-}" ];            then BASE_OPTS="$BASE_OPTS -e ansible_host=${VM_IP}"; fi
if [ -n "${BASE_DOMAIN:-}" ];      then BASE_OPTS="$BASE_OPTS -e base_domain=${BASE_DOMAIN}"; fi
if [ -n "${INSTANCE_NAME:-}" ];    then BASE_OPTS="$BASE_OPTS -e instance_name=${INSTANCE_NAME}"; fi
if [ -n "${AUTH_MODE:-}" ];        then BASE_OPTS="$BASE_OPTS -e auth_mode=${AUTH_MODE}"; fi
# Injected only when set, like the others. It used to be passed unconditionally as
# `-e enable_keycloak=${ENABLE_KEYCLOAK:-false}`, and an extra-var outranks group_vars:
# the shipped default in inventory/group_vars/all.yml could never take effect, and an
# empty ENABLE_KEYCLOAK in .env silently became false.
if [ -n "${ENABLE_KEYCLOAK:-}" ];  then BASE_OPTS="$BASE_OPTS -e enable_keycloak=${ENABLE_KEYCLOAK}"; fi
if [ -n "${POSTGRES_PASSWORD:-}" ];then BASE_OPTS="$BASE_OPTS -e postgres_password=${POSTGRES_PASSWORD}"; fi
if [ -n "${USE_LETSENCRYPT:-}" ];  then BASE_OPTS="$BASE_OPTS -e use_letsencrypt=${USE_LETSENCRYPT}"; fi
# ACME contact address and staging toggle. These belong in .env (per-operator), not in
# group_vars: a shipped default would put one person's address on every deployment.
# group_vars now defaults letsencrypt_email to "" so the preflight assert in
# deploy_mydocker_stack.yml fails loudly when nobody has set it.
if [ -n "${LETSENCRYPT_EMAIL:-}" ];   then BASE_OPTS="$BASE_OPTS -e letsencrypt_email=${LETSENCRYPT_EMAIL}"; fi
if [ -n "${LETSENCRYPT_STAGING:-}" ]; then BASE_OPTS="$BASE_OPTS -e letsencrypt_staging=${LETSENCRYPT_STAGING}"; fi
# Host-key verification stays ON by default. Disable explicitly only for a
# first-boot / throwaway VM whose host key you do not yet trust:
#   export INSECURE_SSH=true
if [ "${INSECURE_SSH:-false}" = "true" ]; then
  export ANSIBLE_SSH_COMMON_ARGS='-o StrictHostKeyChecking=no'
  echo "WARNING: SSH host-key verification DISABLED (INSECURE_SSH=true)."
fi

# wait for ssh on target host only if explicitly requested
# set USE_SSH_WAIT=true to enable; otherwise we assume SSH is available
if [ -n "${USE_SSH_WAIT:-}" ]; then
  INVENTORY_HOST="${VM_IP:-}"   # prefer the .env override; fall back to inventory
  if [ -z "$INVENTORY_HOST" ]; then
    INVENTORY_HOST_LINE=$(grep -m1 ansible_host inventory/monolith.yml || true)
    [ -n "$INVENTORY_HOST_LINE" ] && \
    INVENTORY_HOST=$(echo "$INVENTORY_HOST_LINE" | sed -n 's/.*ansible_host=\([^ ]*\).*/\1/p')
  fi
  if [ -n "$INVENTORY_HOST" ]; then
    echo "Waiting for SSH on ${INVENTORY_HOST}..."
    # omit explicit timeout so wait_for_ssh.sh uses its default (300s)
    bash "$(dirname "$0")/wait_for_ssh.sh" "$INVENTORY_HOST" "${ANSIBLE_USER:-ubuntu}" || true
  fi
else
  echo "USE_SSH_WAIT not set; skipping SSH wait"
fi

run_playbook(){
  # The playbook first, then any per-playbook flags. They used to be dropped: the function
  # read "$1" and ignored everything after it, so a caller that added `-e foo=bar` got a run
  # without it and no warning. Same failure the argument parser above documents.
  local playbook="$1"; shift
  local playbook_args=("$@")
  # support password or key authentication
  ARGS=""
  # Secrets go in a 0600 vars file passed as -e @file, NOT inline -e, so they
  # never appear in process arguments (visible via ps to any local user).
  local secrets_file
  secrets_file="$(mktemp)"; chmod 600 "$secrets_file"
  if [ "$USE_SSH_KEY" = "true" ]; then
    ARGS="$ARGS -e ansible_ssh_private_key_file=$SSH_KEY_PATH"
    # provide public key path so bootstrap can install it
    ARGS="$ARGS -e ssh_public_key=$SSH_KEY_PATH.pub"
  else
    if [ -n "$SSH_PASS" ]; then
      printf 'ansible_ssh_pass: "%s"\n' "$SSH_PASS" >> "$secrets_file"
    elif ssh-add -l >/dev/null 2>&1; then
      # An ssh agent holding at least one identity. Neither a password nor a key file in
      # assets/ is needed, and asking for a password here would stall a run that would
      # otherwise succeed. Cloud images that ship with a key and no password land here.
      echo "Using the ssh agent for authentication."
    else
      ARGS="$ARGS -k"
    fi
  fi
  if [ -n "$BECOME_PASS" ]; then
    printf 'ansible_become_pass: "%s"\n' "$BECOME_PASS" >> "$secrets_file"
  elif [ "${BECOME_NOPASSWD:-false}" = "true" ]; then
    # Declared passwordless sudo. Ubuntu cloud images give the default user exactly that,
    # and prompting for a password nobody has set stalls the run.
    :
  else
    # prompt for privilege escalation if no become password set
    ARGS="$ARGS -K"
  fi
  if [ -s "$secrets_file" ]; then ARGS="$ARGS -e @$secrets_file"; fi
  # allow starting the 'deploy_mydocker_stack.yml' playbook at a specific task
  # Forward wrapper-provided ansible flags (e.g. --check) in addition to constructed ARGS
  local rc=0
  if [ "$playbook" = "playbooks/deploy_mydocker_stack.yml" ] && [ -n "$START_AT_TASK" ]; then
    ansible-playbook $ARGS $BASE_OPTS --start-at-task "$START_AT_TASK" $EXTRA_ANSIBLE_FLAGS \
      "${playbook_args[@]}" "$playbook" || rc=$?
  else
    ansible-playbook $ARGS $BASE_OPTS $EXTRA_ANSIBLE_FLAGS "${playbook_args[@]}" "$playbook" || rc=$?
  fi
  rm -f "$secrets_file"
  return $rc
}

# if a playbook argument was provided (with optional flags), run only that playbook and exit
# ensure certificates are deployed before the main stack
if [ -n "$PLAYBOOK_ARG" ]; then
  if [ "$PLAYBOOK_ARG" = "playbooks/deploy_mydocker_stack.yml" ]; then
    run_playbook playbooks/deploy_certificates.yml
  fi
  run_playbook "$PLAYBOOK_ARG"
  exit $?
fi

run_playbook playbooks/bootstrap_system.yml
run_playbook playbooks/install_docker.yml
run_playbook playbooks/init_swarm.yml
run_playbook playbooks/deploy_certificates.yml
# Harbor is optional and not Caddy-routed; off by default (set ENABLE_HARBOR=true).
if [ "${ENABLE_HARBOR:-false}" = "true" ]; then
  run_playbook playbooks/deploy_harbor.yml
else
  echo "Skipping Harbor (set ENABLE_HARBOR=true to include)."
fi
# CAS is owned by the stack service behind Caddy. Do NOT deploy a standalone CAS
# container here — the stack used to remove it, creating a dueling lifecycle and a
# dead post-deploy health check. The stack now owns CAS end-to-end.
# Keycloak serves the shipped auth_mode, "oidc"; CAS stays deployed behind the flag.
# Always run the playbook: its first task is `meta: end_play` when enable_keycloak is
# false, so it owns the decision. Deciding here as well is how a blank ENABLE_KEYCLOAK
# produced an OIDC stack with no Keycloak behind it.
run_playbook playbooks/deploy_keycloak.yml
run_playbook playbooks/deploy_mydocker_stack.yml
# Real certificate, after the stack, because obtaining one ends with a Caddy reload and
# Caddy has to exist to be reloaded. Until this was wired in, the playbook only ever ran
# when someone already knew it existed, so every install served the self-signed
# certificate. certificates_optional makes it skip with a message on a deployment that has
# no ACME path here, instead of failing the install at its last step.
run_playbook playbooks/certificates.yml -e certificates_optional=true
run_playbook playbooks/post_deploy.yml
# Smoke test runs last so the deploy completes regardless. Set SKIP_SMOKE=true to skip.
if [ "${SKIP_SMOKE:-false}" = "true" ]; then
  echo "Skipping smoke test (SKIP_SMOKE=true)."
else
  run_playbook playbooks/test_installation.yml
fi
