# MyDocker Monolith

Single-host [Ansible](https://www.ansible.com/) deployment of the **MyDocker** platform, a
Docker Swarm based system for managing student development environments. Reverse proxy,
frontend, backend, Docker API, database and login provider all run on **one** Ubuntu 22.04 VM.

## Where to start

**Installing it?** [docs/GETTING_STARTED.md](docs/GETTING_STARTED.md) takes you from nothing to
a working platform, with the decisions already made. Every option it leaves out is in
[docs/technical/INSTALL_FOR_TEACHERS.md](docs/technical/INSTALL_FOR_TEACHERS.md).

**Operating it?** [docs/technical/RUNNING_THE_PLAYBOOKS.md](docs/technical/RUNNING_THE_PLAYBOOKS.md)
is the reference: make targets, individual playbooks, the install sequence, the environment.

**Something looks wrong?** [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md).

## The minimal invocation

```bash
make init          # create .env from the template, then edit it
make preflight     # tools, settings, names and ports, before committing 40 minutes
make install       # the full sequence
```

Settings live in two files and nowhere else: `.env` for anything about your machine and site,
created from [`.env.example`](.env.example); and
[`inventory/group_vars/all.yml`](inventory/group_vars/all.yml) for everything the playbooks
read, including the accounts that can log in and the pinned component versions.

## Documentation

- [docs/GETTING_STARTED.md](docs/GETTING_STARTED.md) - from nothing to a working platform
- [docs/FIRST_COURSE.md](docs/FIRST_COURSE.md) - create a course and let your students in
- [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md) - what to do when something looks wrong
- [docs/technical/](docs/technical/) - architecture, names and certificates, the registry,
  accounts, the full installation guide, and running the playbooks directly
