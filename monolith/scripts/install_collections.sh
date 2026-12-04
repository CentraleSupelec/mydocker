#!/usr/bin/env bash
# Install the pinned Ansible collections, and decide when not to.
#
# Called by run_ansible.sh with the virtualenv already active. A separate file because it
# is the part with the interesting decisions in it, and ci/test_collections_gate.sh drives
# it directly.
#
# The install used to run on EVERY invocation, so an outage at Galaxy or at GitHub aborted
# the run before Ansible started, on a machine that already had every collection it needed.
# That takes out `make renew` and `make status`, which is when the operator can least afford
# it and has the least idea why: the certificate renewal they came to run never happened
# because an unrelated service was down.
#
# So the install is driven by whether requirements.yml has changed since the last successful
# one. The digest is the stamp, and it also decides what a failed install means:
#
#   digest unchanged  the last successful install was for these exact pins, so the
#                     collections on disk are the ones being asked for. A failure now
#                     changes nothing, and the run continues with a warning.
#   digest changed    the pins are not the ones on disk. Continuing would run playbooks
#                     against collection versions nobody asked for, so this fails, whatever
#                     the cause: unreachable Galaxy, a bad git ref, a full disk, a
#                     permission error. The cause is not classified, because the decision
#                     does not depend on it.
#
# FORCE_GALAXY_INSTALL=true reinstalls even when the digest matches; a failure there is
# still only tolerated on the unchanged-digest terms above.
set -e

requirements_file="${1:-requirements.yml}"
[ -f "$requirements_file" ] || exit 0

helper="$(dirname "$0")/check_collections.py"

# Ansible's own answer, so ansible.cfg and any ANSIBLE_COLLECTIONS_PATH override are
# followed and the search policy is not restated here.
collections_search="$(python3 "$helper" paths)"
collections_dir="${collections_search%%:*}"
stamp_file="$collections_dir/.requirements.sha256"

requirements_digest="$(python3 "$helper" hash "$requirements_file")"
installed_digest="$(cat "$stamp_file" 2>/dev/null || true)"
digest_matches=false
[ -n "$installed_digest" ] && [ "$requirements_digest" = "$installed_digest" ] && digest_matches=true

if [ "$digest_matches" = true ] \
   && [ "${FORCE_GALAXY_INSTALL:-false}" != "true" ] \
   && python3 "$helper" present "$requirements_file" "$collections_search"; then
  echo "Ansible collections already match requirements.yml; skipping the Galaxy install."
  exit 0
fi

echo "Installing Ansible collections from $requirements_file"
if ansible-galaxy collection install -r "$requirements_file" --force; then
  mkdir -p "$collections_dir"
  printf '%s\n' "$requirements_digest" > "$stamp_file"
  exit 0
fi

if [ "$digest_matches" = true ] \
   && python3 "$helper" present "$requirements_file" "$collections_search"; then
  # Said out loud, every time. A silent fallback here would turn a broken installer, a
  # revoked credential or a disk with no room left into a green run.
  echo "WARNING: installing collections failed." >&2
  echo "WARNING: continuing with the collections already installed, which match the" >&2
  echo "WARNING: pins in $requirements_file recorded at the last successful install." >&2
  exit 0
fi

echo "ERROR: the collections in $requirements_file could not be installed, and what is" >&2
echo "ERROR: on this controller does not match them. Fix the error above and retry;" >&2
echo "ERROR: running against the wrong collection versions is not an improvement." >&2
exit 1
