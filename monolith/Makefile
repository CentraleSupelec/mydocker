# MyDocker Monolith — operator entry points.
#
#   make            show this help
#   make preflight  check everything BEFORE the 40-minute install
#   make install    install MyDocker on the VM
#
# Full walkthrough for non-experts: docs/GETTING_STARTED.md
#
# Every target is a thin wrapper over scripts/run_ansible.sh or a playbook —
# nothing here is a second implementation, so the Makefile cannot drift into
# disagreeing with the documented commands.

SHELL := /bin/bash
.DEFAULT_GOAL := help

ENV_FILE := .env
RUN      := ./scripts/run_ansible.sh

# Load .env for targets that need to know the site identity. Missing file is not
# an error here (help/init must work without it); targets that require it call
# require-env.
ifneq (,$(wildcard $(ENV_FILE)))
include $(ENV_FILE)
export
endif

INSTANCE_NAME ?= mydocker-monolith
RUN_DOMAIN    := $(INSTANCE_NAME)-run.$(BASE_DOMAIN)
CAS_DOMAIN    := $(INSTANCE_NAME)-cas.$(BASE_DOMAIN)
KEYCLOAK_DOMAIN := $(INSTANCE_NAME)-keycloak.$(BASE_DOMAIN)
# Read out of inventory/group_vars/all.yml rather than repeated here: a wrong default in
# this file skips the checks that guard a real install, and a copy that can disagree
# eventually does. Empty means the read failed, and an empty default silently resolves to
# "not true", so that stops the run instead.
GROUP_VARS := inventory/group_vars/all.yml
AUTH_MODE_DEFAULT := $(shell sed -n 's/^auth_mode: *"\{0,1\}\([a-z]*\)"\{0,1\} *$$/\1/p' $(GROUP_VARS))
ENABLE_KEYCLOAK_DEFAULT := $(shell sed -n 's/^enable_keycloak: *\([a-z]*\) *$$/\1/p' $(GROUP_VARS))
ifeq ($(strip $(AUTH_MODE_DEFAULT)),)
$(error could not read auth_mode from $(GROUP_VARS))
endif
ifeq ($(strip $(ENABLE_KEYCLOAK_DEFAULT)),)
$(error could not read enable_keycloak from $(GROUP_VARS))
endif

.PHONY: help init preflight install admin test status urls diagnose renew certs lint backup restore

help: ## Show the available commands
	@echo "MyDocker Monolith"
	@echo ""
	@echo "  Setting up for the first time? Read docs/GETTING_STARTED.md"
	@echo ""
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
	  | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[1m%-12s\033[0m %s\n", $$1, $$2}'
	@echo ""
	@echo "  Typical first run:  make init  ->  edit .env  ->  make preflight  ->  make install"
	@echo ""

# Passwords init fills with random values in a new .env. Letters and digits only: .env is
# sourced, and run_ansible.sh forwards values in a space-split -e string, so a $, a quote or
# a space would break the deploy. An existing .env is never touched, because both database
# passwords are fixed at the first install and a new value afterwards stops the deploy.
INIT_SECRETS := KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD POSTGRES_PASSWORD

init: ## Create your .env from the template, with random passwords
	@if [ -f $(ENV_FILE) ]; then \
	  echo "$(ENV_FILE) already exists — leaving it alone."; \
	else \
	  umask 077; tmp="$(ENV_FILE).tmp"; \
	  cp .env.example "$$tmp" || exit 1; \
	  for v in $(INIT_SECRETS); do \
	    p=$$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32); \
	    if ! grep -q "^$$v=" "$$tmp" || [ $${#p} -ne 32 ]; then \
	      echo "make init: could not set $$v in $(ENV_FILE)"; rm -f "$$tmp"; exit 1; \
	    fi; \
	    awk -v k="$$v" -v p="$$p" 'index($$0, k "=") == 1 { $$0 = k "=" p } { print }' \
	      "$$tmp" >"$$tmp.new" && mv "$$tmp.new" "$$tmp" || { rm -f "$$tmp" "$$tmp.new"; exit 1; }; \
	  done; \
	  mv "$$tmp" $(ENV_FILE) || { \
	    echo "make init: could not create $(ENV_FILE)"; rm -f "$$tmp"; exit 1; }; \
	  echo "Created $(ENV_FILE) with random passwords. Keep this file: the database passwords"; \
	  echo "cannot change after the install. Edit it, then run: make preflight"; \
	fi

require-env:
	@test -f $(ENV_FILE) || { echo "No $(ENV_FILE) — run 'make init' first."; exit 1; }

preflight: require-env ## Check DNS, ports and settings BEFORE installing
	@fail=0; \
	echo "== tools on this machine =="; \
	for t in dig nc curl; do \
	  if command -v $$t >/dev/null 2>&1; then echo "  ok       $$t"; \
	  else echo "  MISSING  $$t (Debian/Ubuntu: apt install dnsutils netcat-openbsd curl; macOS: brew install bind)"; fail=1; fi; \
	done; \
	if [ -f .venv/bin/activate ] && [ -x .venv/bin/pip ]; then echo "  ok       python3 venv"; \
	else tmp=$$(mktemp -d); \
	  if python3 -m venv "$$tmp/v" >/dev/null 2>&1; then echo "  ok       python3 venv"; \
	  else echo "  MISSING  python3-venv (Debian/Ubuntu: sudo apt install python3-venv)"; fail=1; fi; \
	  rm -rf "$$tmp"; \
	fi; \
	echo "== settings =="; \
	for v in VM_IP BASE_DOMAIN INSTANCE_NAME; do \
	  if [ -z "$${!v}" ]; then echo "  MISSING  $$v is not set in $(ENV_FILE)"; fail=1; \
	  else echo "  ok       $$v=$${!v}"; fi; \
	done; \
	if [ "$${ENABLE_KEYCLOAK:-$(ENABLE_KEYCLOAK_DEFAULT)}" = "true" ]; then \
	  for v in KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD; do \
	    if [ -z "$${!v}" ]; then echo "  MISSING  $$v is required when ENABLE_KEYCLOAK=true"; fail=1; \
	    else echo "  ok       $$v is set"; fi; \
	  done; \
	  case "$$KEYCLOAK_ADMIN_PASSWORD" in \
	    changeme|admin|secret) echo "  ERROR    KEYCLOAK_ADMIN_PASSWORD is a shipped placeholder - choose your own"; fail=1;; \
	  esac; \
	  if [ -n "$$KEYCLOAK_ADMIN_PASSWORD" ] && [ $${#KEYCLOAK_ADMIN_PASSWORD} -lt 12 ]; then \
	    echo "  ERROR    KEYCLOAK_ADMIN_PASSWORD is shorter than 12 characters"; fail=1; \
	  fi; \
	  if [ "$$KEYCLOAK_DB_PASSWORD" = "keycloakpass" ]; then \
	    echo "  ERROR    KEYCLOAK_DB_PASSWORD is the shipped placeholder - choose your own"; fail=1; \
	  fi; \
	fi; \
	if [ "$$USE_LETSENCRYPT" != "false" ] && [ -z "$$LETSENCRYPT_EMAIL" ]; then \
	  echo "  MISSING  LETSENCRYPT_EMAIL is required unless USE_LETSENCRYPT=false"; fail=1; \
	elif [ "$$USE_LETSENCRYPT" != "false" ]; then \
	  case "$$(printf '%s' "$$LETSENCRYPT_EMAIL" | tr '[:upper:]' '[:lower:]')" in \
	    *@example.com|*@example.org|*@example.net) \
	      echo "  ERROR    LETSENCRYPT_EMAIL=$$LETSENCRYPT_EMAIL - Let's Encrypt refuses example.* addresses, so no certificate is issued"; fail=1;; \
	    *) echo "  ok       LETSENCRYPT_EMAIL=$$LETSENCRYPT_EMAIL (staging=$${LETSENCRYPT_STAGING:-unset})";; \
	  esac; \
	  case "$$(printf '%s' "$${LETSENCRYPT_STAGING:-false}" | tr '[:upper:]' '[:lower:]')" in \
	    true|yes|on|1) staging=true;; *) staging=false;; \
	  esac; \
	  if [ "$$staging" = "true" ] && [ "$${AUTH_MODE:-$(AUTH_MODE_DEFAULT)}" = "oidc" ]; then \
	    echo "  ERROR    LETSENCRYPT_STAGING=true with AUTH_MODE=oidc (the default) - the backend does not trust"; \
	    echo "           practice certificates and never starts. Set LETSENCRYPT_STAGING=false"; fail=1; \
	  elif [ "$$staging" != "true" ]; then \
	    echo "  NOTE     real certificates: Let's Encrypt gives at most 5 per week for these addresses."; \
	    echo "           Running 'make install' again on this VM uses none. A new or rebuilt VM with the"; \
	    echo "           same addresses, or deleting /var/lib/lego, uses one. See docs/KNOWN_ISSUES.md"; \
	  fi; \
	fi; \
	case "$$BASE_DOMAIN" in \
	  *"$$INSTANCE_NAME"*) echo "  ERROR    BASE_DOMAIN contains INSTANCE_NAME - hostnames will double up"; fail=1;; \
	esac; \
	echo "== accounts =="; \
	mellon=$$(bash scripts/list_default_password_users.sh inventory/group_vars/all.yml); \
	if [ -n "$$mellon" ]; then \
	  echo "  WARNING  still on the shipped password 'Mellon' (list:account):"; \
	  printf '%s\n' "$$mellon" | sed 's/^/             /'; \
	  echo "           Anyone who has read this installer can sign in with them. Change or remove"; \
	  echo "           them in inventory/group_vars/all.yml (step 4 of docs/GETTING_STARTED.md)."; \
	else echo "  ok       no account on the shipped password"; fi; \
	echo "== DNS (every name below must return $$VM_IP) =="; \
	hosts="$(RUN_DOMAIN) wildcard-probe.$(RUN_DOMAIN) $(CAS_DOMAIN)"; \
	if [ "$${ENABLE_KEYCLOAK:-$(ENABLE_KEYCLOAK_DEFAULT)}" = "true" ]; then \
	  hosts="$$hosts $(KEYCLOAK_DOMAIN)"; \
	fi; \
	for h in $$hosts; do \
	  got=$$(dig +short "$$h" 2>/dev/null | grep -E '^[0-9.]+$$' | tail -1); \
	  if [ "$$got" = "$$VM_IP" ]; then echo "  ok       $$h"; \
	  elif [ -z "$$got" ]; then echo "  MISSING  $$h does not resolve"; fail=1; \
	  else echo "  WRONG    $$h -> $$got (expected $$VM_IP)"; fail=1; fi; \
	done; \
	echo "           (the wildcard-probe name is nonsense on purpose — it tests the '*' record)"; \
	echo "== ports on $$VM_IP =="; \
	for p in 22 80 443; do \
	  if nc -z -G 5 "$$VM_IP" $$p 2>/dev/null || nc -z -w 5 "$$VM_IP" $$p 2>/dev/null; then \
	    echo "  ok       $$p open"; \
	  elif [ "$$p" = "22" ]; then \
	    echo "  CLOSED   22 unreachable - the installer connects over SSH, so this must work"; fail=1; \
	  else \
	    curl -s -o /dev/null --connect-timeout 5 "http://$$VM_IP:$$p/" >/dev/null 2>&1; rc=$$?; \
	    if [ "$$rc" = "7" ]; then \
	      echo "  ok       $$p reachable, nothing serving yet (Caddy binds it during install)"; \
	    elif [ "$$rc" = "28" ]; then \
	      echo "  BLOCKED  $$p no answer at all - something is dropping the packets$$( [ $$p = 80 ] && echo '; Let'\''s Encrypt needs 80' )"; fail=1; \
	    else \
	      echo "  ok       $$p answered (curl rc=$$rc)"; \
	    fi; \
	  fi; \
	done; \
	echo "           (before the first install, 80 and 443 have no listener yet: 'reachable,"; \
	echo "            nothing serving' is the expected and correct result for them)"; \
	echo ""; \
	if [ $$fail -eq 0 ]; then echo "PREFLIGHT OK — run: make install"; \
	else echo "PREFLIGHT FAILED — fix the items above first (see docs/GETTING_STARTED.md)."; exit 1; fi

install: require-env ## Install MyDocker on the VM (30-45 min)
	$(RUN)

# `USER` is always present in the environment, and make imports the environment as
# variables — so a bare `make admin` would silently promote whoever is logged in on
# the laptop. $(origin) distinguishes "typed on the command line" from "inherited",
# so USER= stays convenient without that trap.
ADMIN_USER := $(if $(filter command line,$(origin USER)),$(USER),$(USER_NAME))

admin: require-env ## Grant admin to a user from your list: make admin USER=marie
	@test -n "$(ADMIN_USER)" || { \
	  echo "Usage: make admin USER=<username> [PASS=<their password>]"; \
	  echo "The user must exist in whichever provider AUTH_MODE selects: keycloak_users"; \
	  echo "for oidc (shipped), cas_users for cas. The playbook logs them in to create"; \
	  echo "their account, so a prior website login is not required. PASS is needed only"; \
	  echo "when the password differs from the one in that list."; exit 1; }
	$(RUN) -e create_back_admin=true -e back_admin_strict=true -e back_admin_username=$(ADMIN_USER) \
	  playbooks/prime_cas_keycloak_back.yml

# PASS reaches the playbook through the environment, not -e: a space or a quote broke the -e
# argument, and make printed the password with the command. $(value) keeps a `$` in it.
admin: export MONOLITH_ADMIN_PASS = $(value PASS)

test: require-env ## Verify a student lab launches end to end
	$(RUN) playbooks/test_lab_launch.yml

# post_deploy runs unfiltered and its exit status is this target's. It used to pipe through
# grep and end in `|| true`, so a failed provider probe was reported as success: the filter
# hid the failed task and `|| true` hid the exit code.
status: require-env ## Show running services and certificate issuers
	@echo "== services =="
	$(RUN) playbooks/post_deploy.yml
	@echo "== certificates =="
	$(RUN) playbooks/check_certificates.yml

urls: require-env ## Print the addresses to open in a browser
	@echo "  MyDocker : https://$(RUN_DOMAIN)"
	@if [ "$${AUTH_MODE:-$(AUTH_MODE_DEFAULT)}" = "oidc" ]; then \
	  echo "  Login    : https://$(RUN_DOMAIN) (Keycloak at https://$(KEYCLOAK_DOMAIN))"; \
	else \
	  echo "  Login    : https://$(CAS_DOMAIN)/cas/login"; \
	fi

renew: require-env ## Get or renew the real certificate now (the browser warns, or it expires soon)
	$(RUN) playbooks/certificates.yml

certs: require-env ## Install the self-signed certificate set on the VM
	$(RUN) playbooks/deploy_certificates.yml

backup: require-env ## Back up certificates, database and images to ~/mydocker-backups
	$(RUN) $(if $(WITH_IMAGES),-e backup_with_images=true,) playbooks/backup.yml

# MODE matters: certificates must be restored BEFORE `make install` so Caddy reuses
# them instead of asking Let's Encrypt for new ones; the database and registry can
# only be restored AFTER, once their container and volume exist.
restore: require-env ## Restore a backup: make restore ARCHIVE=<file> [MODE=certs|data]
	@test -n "$(ARCHIVE)" || { \
	  echo "Usage: make restore ARCHIVE=~/mydocker-backups/mydocker-backup-<ts>.tar.gz [MODE=certs|data]"; \
	  echo "  MODE=certs   before 'make install' (certificates only)"; \
	  echo "  MODE=data    after 'make install'  (database, registry, student data)"; \
	  echo "  no MODE      everything, on a host that is already running"; exit 1; }
	$(RUN) -e restore_archive=$(ARCHIVE) $(if $(MODE),-e restore_mode=$(MODE),) \
	  playbooks/restore.yml

# The archive path is the fetch dest in playbooks/fetch_install_check.yml; keep the two equal.
DIAGNOSE_ARCHIVE := artifacts/install_check.tgz

diagnose: require-env ## Collect diagnostics to share when asking for help
	$(RUN) playbooks/fetch_install_check.yml
	@echo ""
	@echo "  Diagnostics saved to: $(CURDIR)/$(DIAGNOSE_ARCHIVE)"
	@echo "  Send this file to whoever supports your installation, privately (email, not a"
	@echo "  public issue): it can hold the sign-in test's login tickets."

lint: ## Syntax-check the playbooks (for developers)
	@source .venv/bin/activate 2>/dev/null; \
	for p in playbooks/*.yml; do \
	  ansible-playbook -i inventory/monolith.yml "$$p" --syntax-check >/dev/null 2>&1 \
	    && echo "  ok   $$p" || echo "  FAIL $$p"; \
	done

# Local, untracked extras (developer tooling). Absent for normal users, and its
# absence is not an error.
-include Makefile.local
