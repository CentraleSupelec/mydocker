# Prerequisites

Gather everything on this page before you start the installation.

## Virtual machines

- Four machines: one web node, one swarm manager, two swarm workers. See
  [Sizing](architecture.md#sizing).
- An NFS export, usually on a fifth machine. See [NFS export](#nfs-export).
- Ubuntu 22.04, fresh install.
- One user with passwordless `sudo` and SSH key access from the control machine (`ubuntu` in
  the example inventory).
- A snapshot of each machine before the installation, so you can start over, if your provider
  offers snapshots.

## Control machine

The machine that runs Ansible. It needs SSH access to the four machines.

- Python 3.9 to 3.11 (the versions `ansible-core` 2.15 runs on), with `ansible-core` 2.15 and
  `netaddr`. A current system often has a newer Python only: installation step 1 shows how to
  get 3.11 without changing the system.
- OpenSSL 3 or later, to generate the secrets. The LibreSSL that macOS ships does not work.

## Network and DNS

- Fixed addresses for the four machines and the NFS server, on a private network.
- With a private network, the default route of each swarm node goes through it. Docker Swarm
  announces the node on the address of its default route, and the overlay traffic between labs
  and the lab reverse proxy is not encrypted.
- The flows in [Network flows and ports](architecture.md#network-flows-and-ports) open, and
  lab ports 10100 to 15000 closed at the network edge. See
  [Exposed ports](security.md#exposed-ports).
- The private network is recommended, not required. With no edge firewall and public addresses
  only, read
  [Machines with public addresses only](security.md#machines-with-public-addresses-only) before
  you start.
- Docker Swarm uses `10.0.0.0/8` for its overlay networks, and the lab reverse proxy uses
  `192.168.0.0/18` and `192.168.64.0/25`. If your machines sit in one of these ranges, change
  `docker_swarm_subnet`, `caddy_overlay_network_subnet` or `caddy_controller_network_subnet`.
- Two DNS records:

| Record | Points at | Example |
|---|---|---|
| Web name | Web node | `mydocker.example.org` |
| Lab wildcard | One or more swarm nodes | `*.labs.example.org` |

## TLS certificates

- Web certificate: nothing to prepare. The installation requests it from Let's Encrypt over
  HTTP-01, so port 80 of the web node must be reachable from the internet, and the web name must
  resolve publicly. The installation offers no option to bring your own web certificate.
- Lab certificate: a wildcard certificate for the lab domain (`*.labs.example.org`), with its
  full chain and private key, as PEM files on the control machine. It must chain to a public
  CA: the back checks lab addresses with its standard Java trust store, and the web play fails
  on an untrusted chain. The lab wildcard must also resolve from the web node. You renew this
  certificate yourself; see [Renew the lab certificate](operations.md#renew-the-lab-certificate).

## Identity provider

MyDocker accepts Keycloak-shaped tokens only. Other OpenID Connect providers do not work yet.

Create in a Keycloak realm:

- A public client, for example `mydocker`:
    - standard flow on, PKCE method `S256`, direct access grants off,
    - redirect URIs `https://<web name>/loginAccept` and `https://<web name>/login*`,
    - web origin `https://<web name>`.
- A realm role `teacher`. Give it to every teacher.
- Users with `preferred_username`, `email`, `given_name` and `family_name` filled.

You need the issuer URL (`https://<keycloak>/realms/<realm>`) and the client id.

## NFS export

- One export for student work, for example `192.0.2.30:/export/mydocker`.
- Read and write for the swarm nodes, with `no_root_squash`: the volume plugin creates
  directories and sets their owners as root. The reference export used
  `rw,sync,no_subtree_check,no_root_squash`.
- No other host needs it. Lab containers are blocked from it at
  [installation step 4](installation.md#4-block-lab-containers-from-the-nfs-server).
- Backed up by its operator. See [Recovery obligations](architecture.md#recovery-obligations-for-storage).

The NFS server is a fifth machine, not one of the four above. If you build it yourself, on
Ubuntu, with an empty data disk. Find its name first: `lsblk` lists it with no partitions and
no mount point, often `/dev/sdb` or `/dev/vdb`. The commands below use `/dev/sdb`; `mkfs`
erases the disk you name, with no way back.

```sh
sudo apt-get install -y nfs-kernel-server
sudo mkfs.ext4 -L mydocker /dev/sdb            # erases the disk
sudo mkdir -p /export
echo 'LABEL=mydocker /export ext4 defaults,nofail 0 2' | sudo tee -a /etc/fstab
sudo mount /export
sudo mkdir /export/mydocker
```

Export a folder of the disk, as above, not the disk's root: every entry at the root of the
export, `lost+found` included, shows up as a volume on the swarm nodes.

Add one line to `/etc/exports`, with the manager and worker addresses, then apply it:

```text
/export/mydocker 192.0.2.10(rw,sync,no_subtree_check,no_root_squash) 192.0.2.21(rw,sync,no_subtree_check,no_root_squash) 192.0.2.22(rw,sync,no_subtree_check,no_root_squash)
```

```sh
sudo exportfs -ra
sudo exportfs -v          # the export, with the three addresses
```

The swarm nodes mount it with NFS version 4, which needs port 2049/tcp only. If the NFS server
is reachable from the internet, allow that port from the swarm nodes only:

```sh
sudo ufw allow 22/tcp
sudo ufw allow from 192.0.2.10 to any port 2049 proto tcp    # once per swarm node
sudo ufw --force enable
```

The blind test installation (see [Notes](installation.md#notes)) used the package, `mkfs`, the
export options and the `ufw` rules above, with the disk mounted directly on `/export/mydocker`.
The `/export` layout with a folder was not tried.

## SMTP

An SMTP relay, a sender address, and an address for operator notifications. The example
inventory expects port 587 with STARTTLS, a username and a password; a relay without login or
without TLS also works, see [SMTP](configuration.md#smtp).

## Container registry

Labs run public images from Docker Hub. A registry is needed only to build course images inside
MyDocker; image builds were not tested by the reference installation.

---

Previous: [Architecture and limits](architecture.md) | [Overview](index.md) | Next: [Installation](installation.md)
