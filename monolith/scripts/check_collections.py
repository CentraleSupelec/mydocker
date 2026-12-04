#!/usr/bin/env python3
"""Answer the questions scripts/install_collections.sh needs about collections.

    check_collections.py hash    <requirements.yml>
        Print a digest of the file. The installer stores it after a successful
        install and compares it on the next run, so the install is repeated when
        the pins change and skipped when they have not.

    check_collections.py paths
        Print Ansible's effective collection search path, separated by the path
        separator. Read from Ansible itself, so ansible.cfg and any
        ANSIBLE_COLLECTIONS_PATH override are honoured and the search policy is
        not restated anywhere else.

    check_collections.py present <requirements.yml> [path1:path2:...]
        Exit 0 when every collection named in the file is installed under one of
        the collection paths, 1 otherwise. With no paths argument, the effective
        search path is used.

Installed means a directory carrying MANIFEST.json, the manifest ansible-galaxy
writes as the last step of an install. Nothing else counts. A bare directory is
not enough: an install that died part-way leaves one behind, and treating that as
usable is how a broken first install gets reported as a working one. galaxy.yml
does not count either, for the same reason one step further along: it is the
source metadata of a collection, present from the first file a half-finished git
checkout writes, and it says nothing about whether the install finished. A
collection used straight from a source checkout is not supported here; it would
need its own mode and its own validation, not a marker that quietly accepts
incomplete trees.

Versions are deliberately not compared. A git-sourced collection reports the
version in its own galaxy.yml, not the ref requirements.yml pins, so an exact
comparison would call every install unsatisfied for ever. The digest covers a
changed pin; this check answers only whether a complete installation is there.

Presence is answered from the filesystem rather than from `ansible-galaxy
collection list`, which exits 0 whether the collection is installed or not
(measured 2026-09-17 on ansible-core 2.21.3) and so cannot be used to tell them
apart.
"""

import hashlib
import os
import sys

MARKERS = ("MANIFEST.json",)


def collection_names(requirements_path):
    # Imported here, not at the top, so `hash` works on any interpreter. PyYAML comes with
    # the virtualenv the wrapper activates; a missing one means this is being run some
    # other way, and saying so beats a traceback.
    try:
        import yaml
    except ImportError:
        print(
            "PyYAML is not available; run this inside the wrapper's virtualenv.",
            file=sys.stderr,
        )
        raise SystemExit(2)

    with open(requirements_path, "rb") as handle:
        document = yaml.safe_load(handle) or {}
    entries = document.get("collections") or []
    names = []
    for entry in entries:
        name = entry if isinstance(entry, str) else (entry or {}).get("name")
        if name:
            names.append(name)
    return names


def effective_paths():
    try:
        from ansible import constants as ansible_constants
    except ImportError:
        print(
            "ansible is not available; run this inside the wrapper's virtualenv.",
            file=sys.stderr,
        )
        raise SystemExit(2)

    return [os.path.expanduser(path) for path in ansible_constants.COLLECTIONS_PATHS]


def is_installed(paths, name):
    namespace, _, collection = name.partition(".")
    if not collection:
        return True
    for path in paths:
        root = os.path.join(path, "ansible_collections", namespace, collection)
        if any(os.path.isfile(os.path.join(root, marker)) for marker in MARKERS):
            return True
    return False


def main(argv):
    if len(argv) < 2:
        print(__doc__, file=sys.stderr)
        return 2
    command = argv[1]

    if command == "paths":
        print(os.pathsep.join(effective_paths()))
        return 0

    if len(argv) < 3:
        print(__doc__, file=sys.stderr)
        return 2
    requirements_path = argv[2]

    if command == "hash":
        with open(requirements_path, "rb") as handle:
            print(hashlib.sha256(handle.read()).hexdigest())
        return 0

    if command == "present":
        if len(argv) > 3:
            paths = [
                os.path.expanduser(part)
                for part in argv[3].split(os.pathsep)
                if part
            ]
        else:
            paths = effective_paths()
        for name in collection_names(requirements_path):
            if not is_installed(paths, name):
                print(f"not installed: {name}", file=sys.stderr)
                return 1
        return 0

    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
