#!/usr/bin/env python3
"""Reject free-form shell/command strings that Ansible cannot split into arguments.

Ansible passes the free-form argument of shell, command, raw and script through
split_args() before the module ever runs. That splitter fails the whole task load on an
odd number of quote characters anywhere in the string, including inside a shell comment,
with:

    Error loading tasks: failed at splitting arguments, either an unbalanced jinja2
    block or quotes

An apostrophe in a comment ("# ... which covers Let's Encrypt production") was enough to
abort a play mid-install. Nothing in the normal gates catches it:

  * ansible-playbook --syntax-check does not resolve include_tasks, which is dynamic, so
    a shared task file is never parsed until the play is executing;
  * ansible-lint accepts the string as valid YAML, because it is;
  * running the script by hand in bash passes, because bash is not the thing that splits
    the arguments.

So this check calls the real splitter on every free-form string in the repository. The fix
when it fires is to pass the script as `cmd:` under the module instead of as the free-form
argument, which hands it to the module verbatim.

Usage: python3 ci/check_freeform_shell.py [path ...]
Exits non-zero and prints file, task name and reason for each offender.
"""

import sys
from pathlib import Path

import yaml
from ansible.parsing.splitter import split_args
from ansible.errors import AnsibleError

# Modules whose bare string argument is free-form and therefore split.
FREEFORM = {"shell", "command", "raw", "script"}
FREEFORM |= {f"ansible.builtin.{m}" for m in list(FREEFORM)}

DEFAULT_PATHS = ["playbooks", "ci"]


def walk(node, path, out):
    """Collect (task_name, module, string) for every free-form usage under node."""
    if isinstance(node, list):
        for item in node:
            walk(item, path, out)
        return
    if not isinstance(node, dict):
        return
    for key, value in node.items():
        if key in FREEFORM and isinstance(value, str):
            out.append((node.get("name", "<unnamed task>"), key, value))
        else:
            walk(value, path, out)


def main(argv):
    targets = argv[1:] or DEFAULT_PATHS
    files = []
    for target in targets:
        p = Path(target)
        if p.is_dir():
            files.extend(sorted(p.rglob("*.yml")))
        elif p.is_file():
            files.append(p)

    failures = []
    checked = 0
    for f in files:
        try:
            doc = yaml.safe_load(f.read_text())
        except yaml.YAMLError as exc:
            failures.append((f, "<file>", f"not valid YAML: {exc}"))
            continue
        usages = []
        walk(doc, f, usages)
        for name, module, text in usages:
            checked += 1
            try:
                split_args(text)
            except AnsibleError as exc:
                failures.append((f, name, f"{module}: {exc}"))

    for f, name, reason in failures:
        print(f"FAIL {f}: task {name!r}: {reason}")
        print("     fix: pass the script as `cmd:` under the module, not as free-form")

    print(
        f"checked {checked} free-form shell/command strings "
        f"in {len(files)} files: {len(failures)} unsplittable"
    )
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
