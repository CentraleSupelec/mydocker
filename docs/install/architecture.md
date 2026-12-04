# Architecture and limits

## Components

| Machine | Runs | Installed by |
|---|---|---|
| Web node | nginx (web interface and API, TLS from Let's Encrypt), the back (Spring Boot, systemd unit `thuv`), PostgreSQL | `centralesupelec.mydocker.web` |
| Swarm manager | Docker Swarm manager, the Docker API (gRPC on port 50000, mutual TLS) | `centralesupelec.mydocker.swarm`, then `centralesupelec.mydocker.web` |
| Swarm workers | Student labs, the volume plugin, the lab reverse proxy (Caddy) | `centralesupelec.mydocker.swarm` |
| NFS server | The export that holds student work | You |
| Identity provider | Keycloak-compatible OpenID Connect | You |
| SMTP relay | Outgoing mail | You |

A student request goes from the browser to the web node. The back asks the Docker API on the
manager for a lab. The Docker API creates a Swarm service on a worker, with a volume on the NFS
export. The student then reaches the lab at `https://<random>.<lab domain>` through the lab
reverse proxy.

## Network flows and ports

| From | To | Port | Purpose |
|---|---|---|---|
| Internet | Web node | 80/tcp | Let's Encrypt HTTP-01 challenge |
| Internet | Web node | 443/tcp | Web interface and API |
| Internet | Swarm nodes | 80/tcp, 443/tcp | Labs, through the lab reverse proxy |
| Web node | Manager | 50000/tcp | Back to Docker API, gRPC with mutual TLS |
| Web node | Swarm nodes | 443/tcp | The back checks that a lab answers before it shows it |
| Web node | Swarm nodes | 10100-15000/tcp | Same check, only for courses with a required TCP port (SSH for example) |
| Web node | Identity provider | 443/tcp | Token validation |
| Web node | SMTP relay | 587/tcp, or the port of your relay | Mail |
| Manager | SMTP relay | 587/tcp, or the port of your relay | Autoscaling error mail only (not used by this installation) |
| Control machine | All four machines | 22/tcp | Ansible |
| Swarm nodes | Swarm nodes | 2377/tcp, 7946/tcp+udp, 4789/udp | Docker Swarm |
| Swarm nodes | NFS server | 2049/tcp | Student work |
| All machines | Internet | 80/tcp, 443/tcp | Ubuntu packages |
| Swarm nodes | Internet | 443/tcp | Docker packages (`download.docker.com`), lab images from Docker Hub |
| Manager, web node | Internet | 443/tcp | MyDocker releases from `github.com` |
| Swarm nodes | Internet | 443/tcp | Python package `docker` from `pypi.org` and `files.pythonhosted.org` |
| Web node | Internet | 443/tcp | Let's Encrypt (`acme-v02.api.letsencrypt.org`), at install and at each renewal |
| Web node | Internet | 443/tcp | At install: `sentry.io` (`sentry-cli`), `dtdg.co` (Datadog Java tracer), `jdk.java.net`, and the OpenJDK 17 archive, whose address is read from `github.com` |

If your network filters outgoing traffic, allow these destinations and the addresses they
redirect to. The list comes from reading the installation code, not from an installation behind
an outgoing filter. The back also starts the Datadog Java tracer, which sends to `localhost:8126`
only; with no Datadog agent installed, its log shows connection errors, which are harmless.

The lab reverse proxy publishes 80 and 443 in Swarm ingress mode: every swarm node answers on
these ports, so the lab DNS record can point at any of them. Each lab's own ports are published
the same way, from the range 10100 to 15000; close that range at the network edge (see
[Exposed ports](security.md#exposed-ports)).

## Sizing

The reference installation used these sizes:

| Machine | vCPU | Memory | Disk |
|---|---|---|---|
| Web node | 2 | 4 GB | 40 GB |
| Manager | 2 | 4 GB | 40 GB |
| Each worker | 4 | 8 GB | 80 GB |
| NFS server | 2 | 2 GB | 20 GB system, 50 GB export |

Labs run on the workers only. Each lab is limited to the CPU and memory set on its course.
Swarm reserves nothing for a lab: it places labs whatever the load of the workers. Size the
workers for the sum of the limits of the labs that run at the same time, and add workers to
run more.

Depending on the course's settings, a student gets one volume per course for the work in that
course, and one personal volume shared across their courses. On the reference installation,
after 15 hours of light use of a desktop lab, the course volume held 11 MB and the personal
volume 8 KB. Size the export for students times courses times the course volume, plus what
students store. Growth over a term is not measured: watch the export's free space (see
[What to watch](operations.md#what-to-watch)).

## Limits of this installation

This installation is not highly available. There is one manager and one web node.

Measured for NFS on the reference installation:

- NFS server lost while labs run: file access in the labs freezes, and SSH logins on the swarm
  nodes can hang. Reboot a frozen node from its hypervisor.
- Export not mounted: the volume plugin refuses new volumes with `backing store not ready`.
  Nothing is written to the node's local disk.
- A node that boots without its export takes about 210 seconds to come up instead of 30.

After the export returns, on each swarm node:

```sh
sudo mount /mnt/mydocker-fs
sudo systemctl restart docker
```

Restarting Docker stops every lab on the node; see
[Restarting Docker on a swarm node](operations.md#restarting-docker-on-a-swarm-node).

A worker lost takes its labs with it; the other workers keep theirs.

Measured for the web node and the manager on the reference installation, each powered off for
three minutes while two labs ran:

- Web node lost: the web interface and the API stop. Running labs keep running and stay
  reachable at their addresses. Nobody can start or stop a lab. After the machine starts again,
  the API answers within about a minute.
- Manager lost: running labs keep running and stay reachable through the workers, and the web
  interface keeps answering. A lab DNS record that points only at the manager stops working.
  After the machine starts again, all nodes are ready within 30 seconds, and the controller
  that configures the lab proxy for new labs within about a minute.

Not tried, from the design: while the manager is down, labs cannot be started or stopped,
because the Docker API runs on the manager. The Docker API removes labs past their end time,
checking every five minutes, so these labs are removed only once the manager is back.

## Recovery obligations for storage

MyDocker does not back up the NFS export. Backup and restore belong to the operator of the NFS
server.

A restore must give back:

- the same export path, mounted at `/mnt/mydocker-fs` on every swarm node,
- the ready marker file at the root of the export (`.mydocker-nfs-ready` in the example
  inventory),
- the files with their owners and modes unchanged.

Then restart Docker on each swarm node as shown above, and restore the database if it is part
of the same recovery (see [Back up and restore the database](operations.md#back-up-and-restore-the-database)).

---

Previous: [Overview](index.md) | Next: [Prerequisites](prerequisites.md)
