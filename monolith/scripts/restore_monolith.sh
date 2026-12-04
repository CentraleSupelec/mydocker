#!/usr/bin/env bash
set -euo pipefail

# Restore counterpart to backup_monolith.sh. Runs ON the VM.
#
# ORDER MATTERS, and it is not the same order as the backup:
#
#   1. Certificates, the ACME store and /var/lib/lego go back BEFORE the stack is deployed,
#      so Caddy and the certificate step find them and issue nothing.
#   2. The database and the registry volume go back AFTER the stack exists, because
#      restoring into them requires the postgres container and the named volume to be
#      there. This script therefore refuses to restore those unless the stack is up.
#   3. Images are loaded whenever - the stack will not start without them if they are
#      missing, so load them before deploying if you have them.
#
# Typical fresh-host sequence:
#
#   ./restore_monolith.sh backup.tar.gz --certs-only   # then deploy
#   ./scripts/run_ansible.sh                           # from the workstation
#   ./restore_monolith.sh backup.tar.gz --data-only    # then restart backend
#
# Or, on a host whose stack is already running, plain `./restore_monolith.sh backup.tar.gz`
# does everything in one pass.
#
# Usage:
#   ./restore_monolith.sh ARCHIVE [--certs-only|--data-only] [--stack NAME] [-y] [--dry-run]

STACK_NAME=${STACK_NAME:-mydocker}
CADDY_DATA_PATH=${CADDY_DATA_PATH:-/data/caddy}
CERT_PATH=${CERT_PATH:-/certs/secret/cert}
STUDENT_DATA=${STUDENT_DATA:-/mnt/mydocker-fs}
CONTEXTS_PATH=${CONTEXTS_PATH:-/var/lib/mydocker/contexts}
REGISTRY_VOLUME=${REGISTRY_VOLUME:-${STACK_NAME}_registry-data}
LEGO_ROOT=${LEGO_ROOT:-/var/lib/lego}
# Comma-separated names this host will ask Let's Encrypt for (restore.yml passes them). When
# set, Let's Encrypt state from the archive is restored only if its certificate covers exactly
# these names. The trap it avoids: same BASE_DOMAIN with another INSTANCE_NAME keeps the
# certificate's file name, so the installer skips its staging rehearsal and then refuses
# production (exit 3). State for another BASE_DOMAIN would be harmless but useless.
EXPECT_SANS=""
ARCHIVE=""
CERTS_ONLY=false
DATA_ONLY=false
ASSUME_YES=false
DRY_RUN=false

usage(){
	cat <<EOF
Usage: $(basename "$0") ARCHIVE [options]
Options:
	--certs-only   Restore only certificates, ACME store, Let's Encrypt state (safe before deploying)
	--data-only    Restore only database, registry volume, student data, build contexts, images
	--stack NAME   Stack name (default: ${STACK_NAME})
	--expect-sans LIST  Restore Let's Encrypt state only if it is for these names
	                    (comma-separated, e.g. '*.example.org,*.mydocker-run.example.org')
	-y, --yes      Skip confirmation
	--dry-run      Show actions, change nothing
	-h, --help     Show this help

OVERWRITES existing data. The database restore in particular replaces roles and
databases wholesale.
EOF
}

while [[ $# -gt 0 ]]; do
	case "$1" in
		--certs-only) CERTS_ONLY=true; shift;;
		--data-only) DATA_ONLY=true; shift;;
		--stack) STACK_NAME="$2"; REGISTRY_VOLUME="${STACK_NAME}_registry-data"; shift 2;;
		--expect-sans) EXPECT_SANS="$2"; shift 2;;
		-y|--yes) ASSUME_YES=true; shift;;
		--dry-run) DRY_RUN=true; shift;;
		-h|--help) usage; exit 0;;
		-*) echo "Unknown option: $1" >&2; usage; exit 2;;
		*) ARCHIVE="$1"; shift;;
	esac
done

[ -z "$ARCHIVE" ] && { echo "ERROR: no archive given" >&2; usage; exit 2; }
[ -f "$ARCHIVE" ] || { echo "ERROR: no such archive: $ARCHIVE" >&2; exit 2; }

say(){ echo "== $*"; }
run(){ if [ "$DRY_RUN" = true ]; then echo "DRY-RUN: $*"; else eval "$@"; fi; }

if [ -f "${ARCHIVE}.sha256" ]; then
	say "Verifying checksum"
	# Verified from the archive's own directory: the sidecar holds a bare filename so it
	# stays valid wherever the pair is copied to.
	( cd "$(dirname "$ARCHIVE")" && sha256sum -c "$(basename "$ARCHIVE").sha256" ) \
		|| { echo "ERROR: checksum mismatch - refusing to restore" >&2; exit 3; }
else
	echo "  WARNING: no ${ARCHIVE}.sha256 alongside the archive; integrity unverified"
fi

STAGE=$(mktemp -d /tmp/mydocker-restore-XXXXXX)
trap 'rm -rf "$STAGE"' EXIT
say "Unpacking to ${STAGE}"
tar -C "$STAGE" -xzf "$ARCHIVE"
echo "  archive taken at: $(cat "${STAGE}/meta/timestamp" 2>/dev/null || echo unknown)"

if [ "$ASSUME_YES" != true ] && [ "$DRY_RUN" != true ]; then
	echo
	echo "This OVERWRITES certificates, database, registry, student data and build contexts on this host."
	read -r -p "Proceed? [y/N] " ans
	case "$ans" in y|Y|yes|YES) ;; *) echo "Aborted."; exit 0;; esac
fi

# ---------------------------------------------------------------- certificates
if [ "$DATA_ONLY" != true ]; then
	say "Certificates and ACME store"
	if [ -f "${STAGE}/certs/caddy-data.tar" ]; then
		run "mkdir -p '$(dirname "$CADDY_DATA_PATH")'"
		run "tar -C '$(dirname "$CADDY_DATA_PATH")' -xf '${STAGE}/certs/caddy-data.tar'"
		# The store holds the ACME account key and every certificate private key.
		run "chmod 700 '$CADDY_DATA_PATH'"
		run "chown -R root:root '$CADDY_DATA_PATH'"
		echo "  restored ${CADDY_DATA_PATH} - Caddy will reuse these instead of re-issuing"
	else
		echo "  (no ACME store in archive)"
	fi
	if [ -f "${STAGE}/certs/cert-path.tar" ]; then
		run "mkdir -p '$(dirname "$CERT_PATH")'"
		run "tar -C '$(dirname "$CERT_PATH")' -xf '${STAGE}/certs/cert-path.tar'"
		echo "  restored ${CERT_PATH}"
	else
		echo "  (no certificate path in archive)"
	fi
	if [ -f "${STAGE}/certs/lego.tar" ]; then
		restore_lego=yes
		if [ -n "$EXPECT_SANS" ]; then
			# Inspected in the temporary unpack dir, also on --dry-run: reading changes nothing.
			# Same SAN reading as the issue/renew script (certificates.yml, cert_sans).
			mkdir -p "${STAGE}/lego-check"
			tar -C "${STAGE}/lego-check" -xf "${STAGE}/certs/lego.tar"
			prod_crt=$(find "${STAGE}/lego-check" -path '*/prod/certificates/*.crt' ! -name '*.issuer.crt' 2>/dev/null | head -n1) || prod_crt=""
			want=$(printf '%s' "$EXPECT_SANS" | tr ',' '\n' | sort | paste -sd, -)
			got=""
			if [ -n "$prod_crt" ]; then
				got=$(openssl x509 -in "$prod_crt" -noout -ext subjectAltName 2>/dev/null \
					| tr -d ' ' | tr ',' '\n' | sed -n 's/^DNS://p' | sort | paste -sd, -) || got=""
			fi
			# Only a production certificate for exactly these names is worth restoring. State for
			# other names can make the installer refuse production (exit 3, see EXPECT_SANS above),
			# and staging-only state carries nothing that costs a real issuance, while its presence
			# would skip the installer's own staging rehearsal.
			if [ -z "$prod_crt" ]; then
				restore_lego=no
				echo "  NOT restoring ${LEGO_ROOT}: the archive holds no real certificate, only practice state."
			elif [ "$got" != "$want" ]; then
				restore_lego=no
				echo "  NOT restoring ${LEGO_ROOT}: its certificate is for [${got}], this host needs [${want}]."
				echo "  The install will request a new certificate for these names."
			fi
		else
			echo "  WARNING: restoring ${LEGO_ROOT} without --expect-sans; restore it only onto a host"
			echo "  with the same BASE_DOMAIN and INSTANCE_NAME, or the install refuses its certificate step."
		fi
		if [ "$restore_lego" = yes ] && [ "$DRY_RUN" = true ]; then
			echo "DRY-RUN: would stop mydocker-cert-renew.timer if active, then replace ${LEGO_ROOT} under its lock"
		elif [ "$restore_lego" = yes ]; then
			# Unpacked next to the target first, so the swap below is two renames.
			parent=$(dirname "$LEGO_ROOT")
			mkdir -p "$parent"
			tmp=$(mktemp -d "${parent}/.lego-restore-XXXXXX")
			tar -C "$tmp" -xf "${STAGE}/certs/lego.tar"
			chmod 700 "$tmp/$(basename "$LEGO_ROOT")"
			chown -R root:root "$tmp/$(basename "$LEGO_ROOT")"
			# No renewal may run while the directory is swapped: stop the timer, and wait for a run
			# already in progress by taking the lock mydocker-cert takes. A manual `make renew`
			# started during the restore is not covered; do not run one.
			timer_was_active=no
			if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet mydocker-cert-renew.timer 2>/dev/null; then
				systemctl stop mydocker-cert-renew.timer
				timer_was_active=yes
			fi
			# `set -e` does not apply inside a subshell tested with `||`, so every step carries its
			# own exit: a failed step must not let the next one run.
			# Exit 10 from the subshell means "kept the current state and put its pair back in
			# CERT_PATH"; 11 means "kept it, but CERT_PATH was not updated".
			rc=0
			(
				if [ -d "$LEGO_ROOT" ]; then
					exec 9>"${LEGO_ROOT}/.lock" || exit 1
					flock -w 900 9 || { echo "ERROR: a certificate run holds ${LEGO_ROOT}/.lock" >&2; exit 75; }
					# Under the lock, so a renewal that was running cannot have produced a newer
					# certificate after this check. A restore onto a running host must not swap a
					# newer certificate for the same names back to an older one: an expired copy
					# would cost an issuance.
					if [ -n "$EXPECT_SANS" ]; then
						cur_crt=$(find "$LEGO_ROOT" -path '*/prod/certificates/*.crt' ! -name '*.issuer.crt' ! -path '*/superseded-*' 2>/dev/null | head -n1) || cur_crt=""
						if [ -n "$cur_crt" ]; then
							cur_sans=$(openssl x509 -in "$cur_crt" -noout -ext subjectAltName 2>/dev/null \
								| tr -d ' ' | tr ',' '\n' | sed -n 's/^DNS://p' | sort | paste -sd, -) || cur_sans=""
							cur_end=$(date -d "$(openssl x509 -in "$cur_crt" -noout -enddate 2>/dev/null | cut -d= -f2)" +%s 2>/dev/null) || cur_end=0
							arc_end=$(date -d "$(openssl x509 -in "$prod_crt" -noout -enddate 2>/dev/null | cut -d= -f2)" +%s 2>/dev/null) || arc_end=0
							if [ "$cur_sans" = "$want" ] && [ "$cur_end" -gt "$arc_end" ]; then
								# The certificate files Caddy serves were overwritten from the archive
								# above. Put back the kept pair, still under the lock, the way
								# mydocker-cert installs it.
								cur_key="${cur_crt%.crt}.key"
								if [ -f "$cur_key" ] && [ -d "$CERT_PATH" ]; then
									install -m 0644 "$cur_crt" "$CERT_PATH/fullchain.pem" || exit 1
									install -m 0600 "$cur_key" "$CERT_PATH/privkey.pem" || exit 1
									exit 10
								fi
								exit 11
							fi
						fi
					fi
					# Moved aside, not merged: a merge can leave certificates for other names
					# next to the restored ones.
					aside="${LEGO_ROOT}.before-restore-$(date -u +%Y%m%dT%H%M%SZ)"
					mv -T "$LEGO_ROOT" "$aside" || exit 1
					# -T: never nest the restored tree inside an existing directory. On failure,
					# put the previous state back rather than leave no state at all.
					mv -T "$tmp/$(basename "$LEGO_ROOT")" "$LEGO_ROOT" || {
						mv -T "$aside" "$LEGO_ROOT" \
							|| echo "ERROR: could not put the previous state back; it is in ${aside}. Move it to ${LEGO_ROOT} before any install, or a new certificate is requested." >&2
						exit 1
					}
				else
					mv -T "$tmp/$(basename "$LEGO_ROOT")" "$LEGO_ROOT" || exit 1
				fi
			) || rc=$?
			[ "$timer_was_active" = yes ] && systemctl start mydocker-cert-renew.timer
			if [ $rc -eq 10 ] || [ $rc -eq 11 ]; then
				rm -rf "$tmp"
				echo "  NOT restoring ${LEGO_ROOT}: this host already holds a newer certificate for these names."
				if [ $rc -eq 10 ]; then
					echo "  Kept it, and put it back in ${CERT_PATH}."
				else
					echo "  Kept it, but ${CERT_PATH} was NOT updated (no key file or no ${CERT_PATH}): run 'make renew'."
				fi
			elif [ $rc -ne 0 ]; then
				echo "ERROR: ${LEGO_ROOT} was not replaced (rc=${rc}). The unpacked copy, if any, is in ${tmp}" >&2
				exit $rc
			else
				rmdir "$tmp" 2>/dev/null || true
				echo "  restored ${LEGO_ROOT} - the install renews this certificate instead of requesting a new one"
			fi
		fi
	else
		echo "  (no Let's Encrypt state in archive - backup older than this script, or Let's Encrypt off)"
	fi
fi

[ "$CERTS_ONLY" = true ] && { say "Certificates restored. Deploy the stack, then re-run with --data-only."; exit 0; }

# ----------------------------------------------------------------------- images
say "Images"
if [ -f "${STAGE}/images/images.tar" ]; then
	run "docker load -i '${STAGE}/images/images.tar'"
else
	echo "  (no images in archive - the stack will rebuild or pull them)"
fi

# -------------------------------------------------------------------- database
say "Postgres"
PG=$(docker ps --filter "name=${STACK_NAME}_postgres" -q | head -n1 || true)
if [ -f "${STAGE}/db/pg_dumpall.sql" ]; then
	if [ -n "$PG" ]; then
		# psql, not pg_restore: pg_dumpall emits plain SQL. Errors are not suppressed -
		# "role already exists" noise is expected on a live cluster, but a genuine failure
		# must be visible rather than swallowed.
		run "docker exec -i '$PG' psql -U '${POSTGRES_USER:-thuv}' -d postgres < '${STAGE}/db/pg_dumpall.sql'"
		echo "  restored. Restart the backend so it picks up the restored schema:"
		echo "    docker service update --force ${STACK_NAME}_backend"
	else
		echo "  SKIPPED: no ${STACK_NAME}_postgres container running."
		echo "  Deploy the stack first, then re-run this script with --data-only."
	fi
else
	echo "  (no database dump in archive)"
fi

# Keycloak's own database, which holds the realm, the client and every user account. Kept
# separate from the platform database above because it is a different container with a
# different role, and because a deployment without Keycloak has neither.
#
# Replayed into a DROPPED and recreated database, with Keycloak stopped first. The obvious
# form -- psql into the live database -- looks like it works: Keycloak holds its schema open,
# every CREATE collides with an object that already exists, psql prints errors and still
# exits 0, and a half-restored realm is left behind with the archived fingerprint installed on
# top of it, which says the result is trustworthy. ON_ERROR_STOP makes SQL failures fatal, and
# the fingerprint is installed only after the restore has succeeded.
if [ -f "${STAGE}/db/keycloak_db.sql" ]; then
	say "Keycloak database"
	KCDB=$(docker ps --filter "name=keycloak-db" -q | head -n1 || true)
	if [ -z "$KCDB" ]; then
		echo "  SKIPPED: no keycloak-db container. Deploy Keycloak first, then restore again."
	else
		KC_USER=${KEYCLOAK_DB_USER:-keycloak}
		KC_NAME=${KEYCLOAK_DB_NAME:-keycloak}
		# Keycloak must not hold connections while its database is dropped, and must not write
		# into a half-restored schema afterwards.
		run "docker stop keycloak" || echo "  (keycloak was not running)"
		if run "docker exec '$KCDB' psql -U '$KC_USER' -d postgres -v ON_ERROR_STOP=1 -c 'DROP DATABASE IF EXISTS \"${KC_NAME}\"'" \
			&& run "docker exec '$KCDB' psql -U '$KC_USER' -d postgres -v ON_ERROR_STOP=1 -c 'CREATE DATABASE \"${KC_NAME}\" OWNER \"${KC_USER}\"'" \
			&& run "docker exec -i '$KCDB' psql -U '$KC_USER' -d '${KC_NAME}' -v ON_ERROR_STOP=1 < '${STAGE}/db/keycloak_db.sql'"; then
			# Only now is the archived fingerprint true of what is on disk. Installing it
			# earlier would vouch for a database that had not been restored.
			if [ -f "${STAGE}/db/keycloak-db-password.sha256" ]; then
				run "install -m 0600 -D '${STAGE}/db/keycloak-db-password.sha256' /var/lib/mydocker/keycloak-db-password.sha256"
			else
				echo "  WARNING: no fingerprint in the archive. The next deploy will adopt whatever"
				echo "  KEYCLOAK_DB_PASSWORD is in .env as the password this database holds, so make"
				echo "  sure it is the one that was in force when the backup was taken."
			fi
			run "docker start keycloak" || true
			echo "  restored. Verify before trusting it:"
			echo "    curl -s http://127.0.0.1:${KEYCLOAK_HTTP_PORT:-8080}/realms/master/.well-known/openid-configuration | head -c 80"
			echo "    and check the realm you use is listed, not just that Keycloak answers"
		else
			echo "  RESTORE FAILED: the database was not restored and the fingerprint was NOT installed."
			echo "  Keycloak is left stopped on purpose, so nothing writes into a half-restored schema."
			echo "  Fix the error above and run the restore again."
			RESTORE_FAILED=1
		fi
	fi
fi

# -------------------------------------------------------------------- registry
say "Registry volume (${REGISTRY_VOLUME})"
if [ -f "${STAGE}/registry/registry-data.tar" ]; then
	if docker volume inspect "$REGISTRY_VOLUME" >/dev/null 2>&1; then
		run "docker run --rm -v '${REGISTRY_VOLUME}':/dst -v '${STAGE}/registry':/src:ro alpine:3.20 tar -C /dst -xf /src/registry-data.tar"
		echo "  restored. Restart the registry so it rereads its storage:"
		echo "    docker service update --force ${STACK_NAME}_registry"
	else
		echo "  SKIPPED: volume ${REGISTRY_VOLUME} does not exist (deploy the stack first)."
	fi
else
	echo "  (no registry data in archive)"
fi

# ----------------------------------------------------------------- student data
say "Student volumes"
if [ -f "${STAGE}/student/student-data.tar" ]; then
	run "mkdir -p '$(dirname "$STUDENT_DATA")'"
	run "tar -C '$(dirname "$STUDENT_DATA")' -xf '${STAGE}/student/student-data.tar'"
	echo "  restored ${STUDENT_DATA}"
else
	echo "  (no student data in archive)"
fi

# --------------------------------------------------------------- build contexts
# A plain host folder bind-mounted into the backend, read only when an image is built or
# its context downloaded: no restart needed. Archives made before the folder existed have
# no contexts/ section.
say "Image build contexts"
if [ -f "${STAGE}/contexts/contexts.tar" ]; then
	# Into CONTEXTS_PATH itself, not its parent: the archive's top folder is named after the
	# source, so a destination with another name would otherwise get a sibling folder.
	run "mkdir -p '${CONTEXTS_PATH}'"
	run "tar -C '${CONTEXTS_PATH}' --strip-components=1 -xf '${STAGE}/contexts/contexts.tar'"
	echo "  restored ${CONTEXTS_PATH}"
else
	echo "  (no build contexts in archive)"
fi

echo
if [ -n "${RESTORE_FAILED:-}" ]; then
	say "Restore finished WITH FAILURES."
	echo "At least one component was not restored; see the errors above. Exiting non-zero so a"
	echo "script calling this one cannot mistake a partial restore for a complete one."
	exit 1
fi

say "Restore finished."
cat <<EOF

Verify before trusting it:
  docker service ls                       # all services 1/1
  ./scripts/run_ansible.sh playbooks/test_installation.yml
  ./scripts/run_ansible.sh playbooks/test_lab_launch.yml
EOF
