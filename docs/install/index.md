# Production installation

Run MyDocker for your school: every student gets a ready-made lab environment in the browser,
one click from the course page, with their work kept between sessions.

This section is for infrastructure engineers. It takes you from four empty virtual machines to
a first lab launched by a student, with TLS, shared storage and your own login, then covers
day-to-day operation. Everything is installed by Ansible, from one inventory.

The single-server installation for a teacher is in the
[`monolith/`](https://github.com/CentraleSupelec/mydocker/tree/main/monolith) folder of the GitHub
repository. Start with its
[getting started guide](https://github.com/CentraleSupelec/mydocker/blob/main/monolith/docs/GETTING_STARTED.md).

## What you get

```text
                        browser
               /                      \
  mydocker.example.org          *.labs.example.org
              |                         |
         [ web node ]          [ worker 1 ] [ worker 2 ]   student labs
              |                     |            |
       gRPC, mutual TLS             +--- NFS ----+--> [ storage ]
              |                     |
         [ manager ] ---- swarm ----+
```

- One web node: web interface, API, database, with a Let's Encrypt certificate.
- One Docker Swarm manager: schedules the labs.
- Two Docker Swarm workers: run the labs, each lab at its own HTTPS address.
- Student work on an NFS export you provide. The volume plugin refuses new volumes while the
  export is missing, so no student volume lands on a local disk by mistake. Labs cannot reach
  the NFS server.
- Login through your Keycloak.

Add workers to run more labs. This installation is not highly available: read
[Architecture and limits](architecture.md) before you plan a production service.

## The path

| Step | What you do | Page |
|---|---|---|
| Before | Four VMs, two DNS records, a lab wildcard certificate, a Keycloak client, an NFS export, an SMTP relay | [Prerequisites](prerequisites.md) |
| 1 | Copy the example inventory, fill it, generate the secrets | [Installation](installation.md#1-prepare-the-control-machine) |
| 2 to 5 | Run four Ansible plays: lab certificate, swarm, NFS isolation, web | [Installation](installation.md#2-put-the-lab-certificate-on-the-swarm-nodes) |
| 6 to 9 | First administrator, cluster, compute type and course, first student lab | [Installation](installation.md#6-create-the-first-administrator) |
| After | Backups, upgrades, certificates, workers, troubleshooting | [Operations](operations.md) |

Copy-paste material (inventory, variables, helper scripts) is in the
[example inventory](examples.md).

## All pages

1. [Architecture and limits](architecture.md)
2. [Prerequisites](prerequisites.md)
3. [Installation](installation.md)
4. [Configuration reference](configuration.md)
5. [Example inventory](examples.md)
6. [Operations](operations.md)
7. [Security](security.md)
8. [Not covered](not-covered.md)

---

Next: [Architecture and limits](architecture.md)
