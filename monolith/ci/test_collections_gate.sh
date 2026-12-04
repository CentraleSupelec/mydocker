#!/usr/bin/env bash
# Drive scripts/install_collections.sh through every decision it can make.
#
# No network. `ansible-galaxy` is a stub that either succeeds, creating the same markers a
# real install leaves, or fails the way an outage, a bad ref or a full disk does. Each case
# asserts the exit status AND which branch ran, because "it exited 0" is also true of the
# branch that silently skips the install.
#
# Run from the repository root with the virtualenv active:
#   python3 -m venv .venv && . .venv/bin/activate   # once
#   ci/test_collections_gate.sh
set -u

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
installer="$repo_root/scripts/install_collections.sh"
helper="$repo_root/scripts/check_collections.py"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

failures=0

# The collections requirements.yml names, written once and read by the stub and by every
# fixture. Derived from the file itself, so a pin added there cannot leave a fixture
# building a tree that no longer represents an install.
fixture_collections="$(python3 - "$repo_root/requirements.yml" <<'PY'
import sys, yaml
document = yaml.safe_load(open(sys.argv[1], "rb")) or {}
for entry in document.get("collections") or []:
    name = entry if isinstance(entry, str) else (entry or {}).get("name")
    if name:
        print(name.replace(".", "/", 1))
PY
)"
export FIXTURE_COLLECTIONS="$fixture_collections"

# A stub that installs: it writes the MANIFEST.json a real install ends with.
cat > "$work/galaxy-ok" <<'STUB'
#!/usr/bin/env bash
echo "stub ansible-galaxy: installing"
for pair in $FIXTURE_COLLECTIONS; do
  target="$STUB_COLLECTIONS/ansible_collections/$pair"
  mkdir -p "$target"
  printf '{}\n' > "$target/MANIFEST.json"
done
STUB

# A stub that fails. Stands for every cause: unreachable Galaxy, bad git ref, no disk.
cat > "$work/galaxy-fail" <<'STUB'
#!/usr/bin/env bash
echo "stub ansible-galaxy: ERROR! failed" >&2
exit 1
STUB

chmod +x "$work/galaxy-ok" "$work/galaxy-fail"

# One case. Sets up a throwaway collections tree and requirements file, then runs the
# installer with the chosen stub and checks status and output.
#
# $1 name  $2 stub  $3 expected exit  $4 expected substring  $5 setup function
# $6 substring that must NOT appear (optional)
run_case() {
  local name="$1" stub="$2" want_rc="$3" want_text="$4" setup="$5" unwanted="${6:-}"
  local case_dir="$work/$name"
  mkdir -p "$case_dir/collections" "$case_dir/bin"
  cp "$repo_root/requirements.yml" "$case_dir/requirements.yml"
  ln -sf "$work/$stub" "$case_dir/bin/ansible-galaxy"

  STUB_COLLECTIONS="$case_dir/collections" "$setup" "$case_dir"

  local output rc=0
  output="$(cd "$case_dir" && \
    PATH="$case_dir/bin:$PATH" \
    STUB_COLLECTIONS="$case_dir/collections" \
    ANSIBLE_COLLECTIONS_PATH="$case_dir/collections" \
    FORCE_GALAXY_INSTALL="${FORCE_FOR_CASE:-false}" \
    bash "$installer" requirements.yml 2>&1)" || rc=$?

  if [ "$rc" != "$want_rc" ]; then
    echo "FAIL $name: exit $rc, expected $want_rc"
    printf '%s\n' "$output" | sed 's/^/      /'
    failures=$((failures + 1))
    return
  fi
  if ! printf '%s\n' "$output" | grep -qF "$want_text"; then
    echo "FAIL $name: output does not contain '$want_text'"
    printf '%s\n' "$output" | sed 's/^/      /'
    failures=$((failures + 1))
    return
  fi
  if [ -n "$unwanted" ] && printf '%s\n' "$output" | grep -qF "$unwanted"; then
    echo "FAIL $name: output contains '$unwanted' and should not"
    printf '%s\n' "$output" | sed 's/^/      /'
    failures=$((failures + 1))
    return
  fi
  echo "ok   $name"
}

setup_empty() { :; }

# A previous successful install of these exact pins.
setup_installed() {
  local case_dir="$1"
  for pair in $FIXTURE_COLLECTIONS; do
    mkdir -p "$case_dir/collections/ansible_collections/$pair"
    printf '{}\n' > "$case_dir/collections/ansible_collections/$pair/MANIFEST.json"
  done
  python3 "$helper" hash "$case_dir/requirements.yml" \
    > "$case_dir/collections/.requirements.sha256"
}

# Installed, but the pins have moved since: the stamp is for a different file.
setup_installed_stale_stamp() {
  local case_dir="$1"
  setup_installed "$case_dir"
  printf 'a-digest-of-some-older-requirements-file\n' \
    > "$case_dir/collections/.requirements.sha256"
}

# What a half-finished install leaves: the directories exist, the manifests do not.
setup_directories_only() {
  local case_dir="$1"
  for pair in $FIXTURE_COLLECTIONS; do
    mkdir -p "$case_dir/collections/ansible_collections/$pair"
  done
  python3 "$helper" hash "$case_dir/requirements.yml" \
    > "$case_dir/collections/.requirements.sha256"
}

# A half-finished git checkout: galaxy.yml is written early and proves only that the source
# metadata is there, so it must not read as a completed install.
setup_galaxy_yml_only() {
  local case_dir="$1"
  for pair in $FIXTURE_COLLECTIONS; do
    mkdir -p "$case_dir/collections/ansible_collections/$pair"
    printf 'namespace: x\nname: y\nversion: 0.0.1\n' \
      > "$case_dir/collections/ansible_collections/$pair/galaxy.yml"
  done
  python3 "$helper" hash "$case_dir/requirements.yml" \
    > "$case_dir/collections/.requirements.sha256"
}

echo "== install_collections.sh =="

# A controller that has never installed anything, with Galaxy up.
run_case first-install galaxy-ok 0 "stub ansible-galaxy: installing" setup_empty

# The motivating case: `make renew` during an outage, pins unchanged. Galaxy is never
# called at all, which is why the outage cannot touch the run. The stub would fail if it
# were, so its absence from the output is the assertion.
run_case renew-during-outage galaxy-fail 0 "skipping the Galaxy install" setup_installed "stub ansible-galaxy"

# Pins changed and the install fails. Continuing would run against versions nobody asked
# for, so this must fail whatever the cause was.
run_case outage-digest-changed galaxy-fail 1 "does not match them" setup_installed_stale_stamp

# Nothing installed and the install fails.
run_case outage-nothing-installed galaxy-fail 1 "does not match them" setup_empty

# Directories without manifests are not an installation.
run_case partial-install-not-accepted galaxy-fail 1 "not installed: centralesupelec.mydocker" setup_directories_only

# Neither is a directory holding only galaxy.yml.
run_case galaxy-yml-only-not-accepted galaxy-fail 1 "not installed: centralesupelec.mydocker" setup_galaxy_yml_only

# FORCE reinstalls even when the digest matches, and succeeds here.
FORCE_FOR_CASE=true run_case forced-install galaxy-ok 0 "stub ansible-galaxy: installing" setup_installed

# A forced install that fails still falls back on the unchanged-digest terms.
FORCE_FOR_CASE=true run_case forced-failure-tolerated galaxy-fail 0 "continuing with the collections already" setup_installed

# ANSIBLE_COLLECTIONS_PATH decides where everything above looked: every case set it, and
# the skip case proves the installer read it rather than a hardcoded path, because the
# stamp and the manifests it found were only ever written there.
echo "== check_collections.py =="

paths="$(ANSIBLE_COLLECTIONS_PATH=/one:/two python3 "$helper" paths)"
case "$paths" in
  /one:/two*) echo "ok   paths-follow-override" ;;
  *) echo "FAIL paths-follow-override: got '$paths'"; failures=$((failures + 1)) ;;
esac

if [ "$failures" -eq 0 ]; then
  echo "collections gate: all cases pass"
  exit 0
fi
echo "collections gate: $failures case(s) failed"
exit 1
