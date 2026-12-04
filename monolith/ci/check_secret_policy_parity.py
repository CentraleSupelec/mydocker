#!/usr/bin/env python3
"""Keep the two copies of the secret policy from drifting apart.

The same rules are written twice on purpose. `make preflight` checks them on the operator's
machine before anything is touched, and the playbooks assert them on the managed host, which
is the only place that can refuse to act. Defence in depth is worth the duplication; silent
divergence is not, because the copy that stops being enforced is the one nobody reads.

This checks that both copies reject the same placeholder values. It deliberately does not try
to parse the whole policy: it compares the set of rejected placeholders, which is the part
that grows when someone adds a password and forgets one side.
"""

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent

# password variable -> the placeholder values neither side may accept
POLICY = {
    "KEYCLOAK_ADMIN_PASSWORD": {"changeme", "admin", "secret"},
    "KEYCLOAK_DB_PASSWORD": {"keycloakpass"},
}


def placeholders_in_makefile() -> dict[str, set[str]]:
    text = (ROOT / "Makefile").read_text()
    found: dict[str, set[str]] = {name: set() for name in POLICY}

    # `case "$$KEYCLOAK_ADMIN_PASSWORD" in changeme|admin|secret)`
    for name in POLICY:
        for match in re.finditer(
            r'case\s+"\$\$' + name + r'"\s+in\s*\\?\s*\n?\s*([a-zA-Z0-9|_-]+)\)', text
        ):
            found[name].update(match.group(1).split("|"))
        # `[ "$$KEYCLOAK_DB_PASSWORD" = "keycloakpass" ]`
        for match in re.finditer(r'"\$\$' + name + r'"\s*=\s*"([^"]+)"', text):
            found[name].add(match.group(1))
    return found


def placeholders_in_playbook() -> dict[str, set[str]]:
    text = (ROOT / "playbooks" / "deploy_keycloak.yml").read_text()
    found: dict[str, set[str]] = {name: set() for name in POLICY}

    var_of = {
        "KEYCLOAK_ADMIN_PASSWORD": "keycloak_admin_password",
        "KEYCLOAK_DB_PASSWORD": "keycloak_db_password",
    }
    for name, var in var_of.items():
        # `- keycloak_admin_password not in ["changeme", "admin", "secret"]`
        for match in re.finditer(var + r'\s+not\s+in\s+\[([^\]]+)\]', text):
            found[name].update(v.strip().strip('"\'') for v in match.group(1).split(","))
        # `- keycloak_db_password != "keycloakpass"`
        for match in re.finditer(var + r'\s*!=\s*"([^"]+)"', text):
            found[name].add(match.group(1))
    return found


# The shipped authentication defaults. group_vars is what the playbooks read and is the only
# copy that decides. The Makefile reads its constants out of that same file, so it is checked
# for still deriving them rather than for agreeing today; a hardcoded value there would skip
# the password checks that guard a real install. The .env template cannot derive anything - an
# operator copies it literally - so its value is compared.
AUTH_DEFAULTS = {
    "auth_mode": ("AUTH_MODE_DEFAULT", "AUTH_MODE"),
    "enable_keycloak": ("ENABLE_KEYCLOAK_DEFAULT", "ENABLE_KEYCLOAK"),
}


def auth_defaults() -> list[str]:
    group_vars = (ROOT / "inventory" / "group_vars" / "all.yml").read_text()
    makefile = (ROOT / "Makefile").read_text()
    template = (ROOT / ".env.example").read_text()
    failures = []

    for key, (make_var, env_var) in AUTH_DEFAULTS.items():
        shipped = re.search(r"^" + key + r':\s*"?([A-Za-z]+)"?\s*$', group_vars, re.M)
        if not shipped:
            failures.append(f"inventory/group_vars/all.yml defines no plain default for {key}")
            continue
        want = shipped.group(1)

        in_make = re.search(r"^" + make_var + r"\s*:?=\s*(.+)$", makefile, re.M)
        if not in_make:
            failures.append(f"Makefile defines no {make_var}")
        # Comment stripped first: `:= cas # $(GROUP_VARS)` is a hardcoded value that
        # satisfies a naive substring test. ci/test_auth_defaults_gate.sh is what actually
        # proves the read happens, by pointing make at a different group_vars file.
        elif "$(GROUP_VARS)" not in in_make.group(1).split("#")[0]:
            failures.append(
                f"Makefile sets {make_var} to a literal; it must read {key} from $(GROUP_VARS), "
                "or the two can disagree without anything noticing"
            )

        in_env = re.search(r"^" + env_var + r"=(\S*)\s*$", template, re.M)
        if not in_env:
            failures.append(f".env.example sets no {env_var}")
        elif in_env.group(1) != want:
            failures.append(
                f".env.example {env_var}={in_env.group(1)} but group_vars ships {key}: {want}"
            )
    return failures


def main() -> int:
    makefile = placeholders_in_makefile()
    playbook = placeholders_in_playbook()
    failures = auth_defaults()

    # Equality, in both directions. Checking only for missing values lets one side grow a
    # rule the other has never heard of, which is drift with the alarm switched off: the
    # operator is refused a password the host would have accepted, or the reverse.
    for name, expected in POLICY.items():
        for where, found in (("make preflight", makefile[name]), ("deploy_keycloak.yml", playbook[name])):
            missing = expected - found
            extra = found - expected
            if missing:
                failures.append(f"{where} does not reject {sorted(missing)} for {name}")
            if extra:
                failures.append(
                    f"{where} rejects {sorted(extra)} for {name}, which the policy here does not list"
                )

    if failures:
        print("policy has drifted:")
        for failure in failures:
            print(f"  {failure}")
        print("\nBoth copies must reject the same placeholders, and the shipped auth defaults")
        print("must match inventory/group_vars/all.yml. Update whichever is behind, and add the")
        print("value to POLICY in this file if the policy itself changed.")
        return 1

    checked = sum(len(v) for v in POLICY.values())
    print(
        f"secret policy parity: {checked} placeholder rules, both copies agree; "
        f"{len(AUTH_DEFAULTS)} auth defaults still tied to group_vars"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
