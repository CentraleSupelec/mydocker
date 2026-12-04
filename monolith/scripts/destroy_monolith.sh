#!/usr/bin/env bash
set -euo pipefail

# Teardown for the single-host MyDocker monolith.
#
# Default: remove the `mydocker` swarm stack and ALL associated runtime state
# (prefixed objects, the stack overlay network, the standalone CAS container,
# the volume plugin) WITHOUT deleting the VM or any on-disk data.
#
# On-disk data (/mnt/mydocker-fs, /certs, /data/harbor) is preserved unless you
# pass --wipe-host. Built images are preserved unless you pass --prune.
#
# Unlike the previous version this script does NOT bury failures behind
# `|| true`: each step reports success/failure and a final pass verifies that
# no targeted residue remains, so "finished" means actually clean.

STACK_NAME=${STACK_NAME:-mydocker}
# Volume plugin to disable/remove (substring match against `docker plugin ls`).
PLUGIN_MATCH=${PLUGIN_MATCH:-mydockervolume}
# Non-swarm containers deployed outside the stack: the dueling standalone CAS, and Keycloak
# with its database. Both were left behind by every teardown before 2026-09-16, where they
# kept caddy-overlay in use and then survived the residual check that is supposed to make
# "finished" mean clean.
EXTRA_CONTAINERS=${EXTRA_CONTAINERS:-"cas keycloak keycloak-db"}
# Stack-adjacent overlay networks that do NOT carry the stack prefix.
EXTRA_NETWORKS=${EXTRA_NETWORKS:-"caddy-overlay"}
# Host data directories wiped only with --wipe-host. The build contexts go with the database
# that --wipe-host drops: the zips are useless without the image records naming them.
# --wipe-db alone keeps them; they are harmless there (UUID names never clash with new uploads).
HOST_DATA_DIRS=${HOST_DATA_DIRS:-"/mnt/mydocker-fs /certs/secret/cert /data/harbor /var/lib/mydocker/contexts"}
# Caddy's ACME store. Never added to HOST_DATA_DIRS: losing it forces a Let's Encrypt
# re-issuance on the next deploy, and those are rate-limited to 5 duplicates per week.
# Kept as a variable so the help text can name the path it is protecting.
CADDY_DATA_PATH=${CADDY_DATA_PATH:-/data/caddy}
# Keycloak's database volume. Like the ACME store, it is NOT removed by default: it holds the
# realm, the client and every user account, none of which exists anywhere else. Removed only
# with --wipe-db, and the password fingerprint beside it goes at the same time, since keeping
# a fingerprint for a database that no longer exists refuses the next install for no reason.
KEYCLOAK_DB_VOLUME=${KEYCLOAK_DB_VOLUME:-keycloak-pgdata}
KEYCLOAK_DB_FINGERPRINT=${KEYCLOAK_DB_FINGERPRINT:-/var/lib/mydocker/keycloak-db-password.sha256}
# Docker system networks that must never be removed.
PROTECTED_NETS="bridge host none docker_gwbridge ingress"

DRY_RUN=false
LEAVE_SWARM=false
PRUNE=false
FORCE=false
KEEP_PLUGIN=false
WIPE_HOST=false
KEEP_DB=true
RESIDUAL=0

usage(){
	cat <<EOF
Usage: $(basename "$0") [options]
Options:
	-y, --yes          Skip confirmation prompts (imply --force)
	--leave-swarm      Leave Docker swarm on this node after cleanup
	--prune            Run 'docker system prune -af --volumes' after cleanup
	--keep-plugin      Do NOT disable/remove the ${PLUGIN_MATCH} volume plugin
	--wipe-db          DESTRUCTIVE: also remove the Postgres data volume (kept by default)
	--wipe-host        DESTRUCTIVE: delete host data dirs (${HOST_DATA_DIRS}) and the DB volume
	--stack NAME       Override stack name (default: ${STACK_NAME})
	--dry-run          Show actions but do not execute
	-h, --help         Show this help

Removes the swarm stack and its runtime objects, the standalone CAS container,
the ${EXTRA_NETWORKS} overlay network(s), and the volume plugin. Host data and
built images are preserved unless --wipe-host / --prune are given. Does NOT
delete the VM. A residual-verification pass runs at the end.

Caddy's ACME store (${CADDY_DATA_PATH}) is preserved by EVERY option above,
including --wipe-host. That is deliberate: it holds the Let's Encrypt account key
and the issued certificates, and re-issuing counts against the 5-duplicates-per-week
limit. Remove it by hand for a genuine cold-start certificate test, and do that
against the LE staging endpoint.
EOF
}

parse_args(){
	while [[ $# -gt 0 ]]; do
		case "$1" in
			-y|--yes) FORCE=true; shift;;
			--leave-swarm) LEAVE_SWARM=true; shift;;
			--prune) PRUNE=true; shift;;
			--keep-plugin) KEEP_PLUGIN=true; shift;;
			--wipe-db) KEEP_DB=false; shift;;
			--wipe-host) WIPE_HOST=true; KEEP_DB=false; shift;;
			--stack) STACK_NAME="$2"; shift 2;;
			--dry-run) DRY_RUN=true; shift;;
			-h|--help) usage; exit 0;;
			*) echo "Unknown option: $1" >&2; usage; exit 2;;
		esac
	done
}

# run CMD...  — execute (or echo under dry-run). Reports failure but does not
# abort the whole teardown; returns the command's status so callers can react.
run(){
	if [ "$DRY_RUN" = true ]; then
		echo "DRY-RUN: $*"
		return 0
	fi
	echo "+ $*"
	if eval "$@"; then
		return 0
	else
		local rc=$?
		echo "  WARN: command failed (rc=$rc): $*" >&2
		return $rc
	fi
}

confirm(){
	[ "$FORCE" = true ] && return 0
	read -r -p "$1 [y/N]: " ans
	case "$ans" in
		[Yy]|[Yy][Ee][Ss]) return 0;;
		*) return 1;;
	esac
}

# Poll until no service carries the stack prefix, or timeout.
wait_for_services_gone(){
	[ "$DRY_RUN" = true ] && return 0
	local tries=30
	while [ $tries -gt 0 ]; do
		if [ -z "$(docker service ls --format '{{.Name}}' 2>/dev/null | grep -E "^${STACK_NAME}(_|-)" || true)" ]; then
			return 0
		fi
		sleep 2
		tries=$((tries - 1))
	done
	echo "  WARN: services with prefix '${STACK_NAME}' still present after wait." >&2
}

remove_stack(){
	echo "== Removing swarm stack: ${STACK_NAME}"
	run "docker stack rm ${STACK_NAME}" || true
	echo "Waiting for stack services to drain..."
	wait_for_services_gone

	# Stragglers: services still matching the prefix.
	local svcs
	svcs=$(docker service ls --format '{{.Name}}' 2>/dev/null | grep -E "^${STACK_NAME}(_|-)" || true)
	for s in $svcs; do run "docker service rm $s" || true; done
}

remove_containers(){
	echo "== Removing leftover containers (stack-prefixed + standalone)"
	# Prefixed task containers (running or exited), matched by name.
	# IDs are flattened to a single space-separated line: run() uses eval, so a
	# multi-line list would be parsed as separate commands.
	local cids
	cids=$(docker ps -a --filter "name=^/${STACK_NAME}[_-]" -q 2>/dev/null | tr '\n' ' ' || true)
	[ -n "${cids// /}" ] && run "docker rm -f $cids" || true

	# Explicit non-swarm extras (e.g. standalone CAS).
	for name in $EXTRA_CONTAINERS; do
		local id
		id=$(docker ps -a --filter "name=^/${name}$" -q 2>/dev/null | tr '\n' ' ' || true)
		[ -n "${id// /}" ] && run "docker rm -f $id" || true
	done

	# Dead/unnamed containers (e.g. exit-state tasks with no name).
	local dead
	dead=$(docker ps -a --filter "status=dead" -q 2>/dev/null | tr '\n' ' ' || true)
	[ -n "${dead// /}" ] && run "docker rm -f $dead" || true
}

remove_harbor(){
	echo "== Harbor"
	# Harbor installs its own compose project under /data/harbor; tear it down
	# with compose if present, otherwise remove only harbor-prefixed containers.
	# Generic-named deps (nginx/redis/registry) are NOT auto-removed to avoid
	# nuking unrelated containers — they are reported instead.
	if [ "$DRY_RUN" != true ] && [ -f /data/harbor/docker-compose.yml ]; then
		if docker compose version >/dev/null 2>&1; then
			run "docker compose -f /data/harbor/docker-compose.yml down --remove-orphans" || true
		else
			run "docker-compose -f /data/harbor/docker-compose.yml down --remove-orphans" || true
		fi
	fi
	local hcids
	hcids=$(docker ps -a --filter "name=^/harbor" -q 2>/dev/null | tr '\n' ' ' || true)
	[ -n "${hcids// /}" ] && run "docker rm -f $hcids" || true
	local stray
	stray=$(docker ps -a --format '{{.Names}}' 2>/dev/null | grep -E '^(nginx|registry|registryctl|redis)$' || true)
	[ -n "$stray" ] && echo "  NOTE: generic-named containers present (possible Harbor deps), NOT auto-removed: $stray"
	return 0
}

remove_volumes(){
	echo "== Removing volumes (stack-prefixed + known DB volumes)"
	local vols
	vols=$(docker volume ls --format '{{.Name}}' 2>/dev/null \
		| grep -E "(^${STACK_NAME}(_|-)|pgdata|keycloak)" || true)
	for v in $vols; do
		if [ "$KEEP_DB" = true ] && echo "$v" | grep -qiE "pgdata|postgres|keycloak.*db|db.*keycloak"; then
			echo "  keep DB volume (--wipe-db to remove): $v"; continue
		fi
		if ! run "docker volume rm $v"; then
			echo "  FAILED to remove volume: $v"
			VOLUME_REMOVAL_FAILED=1
		fi
	done
	# The fingerprint describes a database that no longer exists, so it goes with it. But only
	# once the volume is actually gone: `docker volume rm` fails while anything still
	# references it, and that failure used to be swallowed by `|| true`. Deleting the sentinel
	# anyway produced the worst pairing available -- a database still holding the old password
	# and nothing left to detect the mismatch, so the next install would adopt whatever was in
	# .env as authoritative.
	if [ "$KEEP_DB" = false ] && [ -f "$KEYCLOAK_DB_FINGERPRINT" ]; then
		if docker volume inspect "$KEYCLOAK_DB_VOLUME" >/dev/null 2>&1; then
			echo "  keeping password fingerprint: ${KEYCLOAK_DB_VOLUME} still exists"
			VOLUME_REMOVAL_FAILED=1
		else
			run "rm -f '$KEYCLOAK_DB_FINGERPRINT'"
		fi
	fi
	return 0
}

remove_networks(){
	echo "== Removing stack overlay networks"
	local nets
	nets=$(docker network ls --format '{{.Name}}' 2>/dev/null \
		| grep -E "^${STACK_NAME}(_|-)" || true)
	# Add explicit stack-adjacent overlays (e.g. caddy-overlay).
	for extra in $EXTRA_NETWORKS; do
		docker network ls --format '{{.Name}}' 2>/dev/null | grep -qx "$extra" && nets="$nets $extra"
	done
	for n in $nets; do
		# Never touch protected system networks.
		if echo "$PROTECTED_NETS" | tr ' ' '\n' | grep -qx "$n"; then
			echo "  skip protected network: $n"; continue
		fi
		# Endpoints detach asynchronously after container/service removal; retry.
		local tries=10
		while [ $tries -gt 0 ]; do
			run "docker network rm $n" && break
			[ "$DRY_RUN" = true ] && break
			docker network ls --format '{{.Name}}' 2>/dev/null | grep -qx "$n" || break
			sleep 2; tries=$((tries - 1))
		done
	done
	return 0
}

remove_plugin(){
	[ "$KEEP_PLUGIN" = true ] && { echo "== Keeping volume plugin (--keep-plugin)"; return 0; }
	echo "== Volume plugin (${PLUGIN_MATCH})"
	local plugs
	plugs=$(docker plugin ls --format '{{.Name}}' 2>/dev/null | grep -E "$PLUGIN_MATCH" || true)
	[ -z "$plugs" ] && { echo "  none present"; return 0; }
	if confirm "Disable and remove volume plugin(s): $plugs ? (volumes backed by it must already be gone)"; then
		for p in $plugs; do
			run "docker plugin disable -f $p" || true
			run "docker plugin rm -f $p" || true
		done
	else
		echo "  Skipping plugin removal."
	fi
}

wipe_host_dirs(){
	[ "$WIPE_HOST" != true ] && { echo "== Preserving host data dirs (pass --wipe-host to delete)"; return 0; }
	echo "== DESTRUCTIVE: host data directories"
	echo "  Targets: ${HOST_DATA_DIRS}"
	if confirm "Permanently DELETE all data under: ${HOST_DATA_DIRS} ?"; then
		for d in $HOST_DATA_DIRS; do
			# Wipe contents, keep the mount root so re-deploy finds an empty dir.
			run "find '$d' -mindepth 1 -maxdepth 1 -exec rm -rf {} +" || true
		done
	else
		echo "  Skipping host wipe."
	fi
}

verify(){
	[ "$DRY_RUN" = true ] && { echo "== (dry-run) skipping residual verification"; return 0; }
	echo "== Residual verification"
	local r
	r=$(docker service ls --format '{{.Name}}' 2>/dev/null | grep -E "^${STACK_NAME}(_|-)" || true)
	[ -n "$r" ] && { echo "  RESIDUAL services: $r"; RESIDUAL=1; }
	for name in $EXTRA_CONTAINERS; do
		docker ps -a --filter "name=^/${name}$" -q 2>/dev/null | grep -q . \
			&& { echo "  RESIDUAL container: $name"; RESIDUAL=1; }
	done
	for extra in $EXTRA_NETWORKS; do
		docker network ls --format '{{.Name}}' 2>/dev/null | grep -qx "$extra" \
			&& { echo "  RESIDUAL network: $extra"; RESIDUAL=1; }
	done
	if [ "$KEEP_PLUGIN" != true ]; then
		docker plugin ls --format '{{.Name}}' 2>/dev/null | grep -qE "$PLUGIN_MATCH" \
			&& { echo "  RESIDUAL plugin: ${PLUGIN_MATCH}"; RESIDUAL=1; }
	fi
	if [ "$KEEP_DB" = false ]; then
		# Both halves, because the failure that matters is the pair: a surviving database with
		# its password sentinel deleted.
		docker volume inspect "$KEYCLOAK_DB_VOLUME" >/dev/null 2>&1 \
			&& { echo "  RESIDUAL volume: ${KEYCLOAK_DB_VOLUME} (--wipe-db was requested)"; RESIDUAL=1; }
		[ -f "$KEYCLOAK_DB_FINGERPRINT" ] \
			&& { echo "  RESIDUAL fingerprint: ${KEYCLOAK_DB_FINGERPRINT}"; RESIDUAL=1; }
	else
		# Kept on purpose, but say so: a fingerprint without its volume refuses the next
		# install, and a volume without its fingerprint silently adopts whatever .env holds.
		if [ -f "$KEYCLOAK_DB_FINGERPRINT" ] && ! docker volume inspect "$KEYCLOAK_DB_VOLUME" >/dev/null 2>&1; then
			echo "  MISMATCH: password fingerprint kept but ${KEYCLOAK_DB_VOLUME} is gone"
			RESIDUAL=1
		fi
	fi
	if [ -n "${VOLUME_REMOVAL_FAILED:-}" ]; then
		echo "  RESIDUAL: at least one volume could not be removed"
		RESIDUAL=1
	fi
	if [ "$WIPE_HOST" = true ]; then
		for d in $HOST_DATA_DIRS; do
			[ -n "$(ls -A "$d" 2>/dev/null || true)" ] && { echo "  RESIDUAL host data: $d"; RESIDUAL=1; }
		done
	fi
	[ "$RESIDUAL" -eq 0 ] && echo "  clean: no targeted residue found."
	return 0
}

main(){
	parse_args "$@"

	command -v docker >/dev/null 2>&1 || { echo "docker CLI not found in PATH. Aborting." >&2; exit 3; }

	echo "Planned actions:"
	echo " - Remove swarm stack: ${STACK_NAME} (+ prefixed services/containers/volumes/networks)"
	echo " - Remove standalone containers: ${EXTRA_CONTAINERS}"
	echo " - Remove overlay networks: ${EXTRA_NETWORKS}"
	echo " - Tear down Harbor compose project if present"
	[ "$KEEP_PLUGIN" = true ] && echo " - Keep volume plugin" || echo " - Remove volume plugin matching: ${PLUGIN_MATCH}"
	[ "$KEEP_DB" = true ] && echo " - Keep Postgres DB volume" || echo " - REMOVE Postgres DB volume"
	[ "$WIPE_HOST" = true ] && echo " - DELETE host data: ${HOST_DATA_DIRS}" || echo " - Preserve host data dirs"
	[ "$PRUNE" = true ] && echo " - Run 'docker system prune -af --volumes'"
	[ "$LEAVE_SWARM" = true ] && echo " - Leave Docker swarm on this node"
	[ "$DRY_RUN" = true ] && echo "(DRY RUN - no changes will be made)"

	if ! confirm "Proceed with the above actions?"; then
		echo "Aborted by user."; exit 0
	fi

	remove_stack
	remove_containers
	remove_harbor
	remove_volumes
	remove_networks
	remove_plugin
	wipe_host_dirs

	if [ "$PRUNE" = true ]; then
		if confirm "Run 'docker system prune -af --volumes' now? (removes unused images/volumes)"; then
			run "docker system prune -af --volumes" || true
		else
			echo "Skipping prune."
		fi
	fi

	if [ "$LEAVE_SWARM" = true ]; then
		if confirm "Leave Docker swarm on this node?"; then
			run "docker swarm leave --force" || true
		else
			echo "Skipping swarm leave."
		fi
	fi

	verify

	if [ "$RESIDUAL" -ne 0 ]; then
		echo "Cleanup finished WITH RESIDUE (see RESIDUAL lines above)." >&2
		exit 1
	fi
	echo "Cleanup finished clean."
}

main "$@"
