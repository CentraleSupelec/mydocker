# Security

## Exposed ports

The lab reverse proxy and every lab port are published in Docker Swarm ingress mode. Each
swarm node, the manager included, answers on all of them. Docker writes its own firewall
rules, so `ufw` or `firewalld` on the node does not filter these ports.

| Port | On | Must be open to |
|---|---|---|
| 80, 443 | Web node | Internet |
| 80, 443 | Swarm nodes | Internet (labs through the lab reverse proxy) |
| 10100 to 15000 | Swarm nodes | Nobody, unless your courses use SSH or other TCP ports. The web node needs them for courses with a required TCP port |
| 50000 | Manager | Web node only |
| 2377/tcp, 7946/tcp+udp, 4789/udp | Swarm nodes | Other swarm nodes only |
| 22 | All four machines | The control machine and your operators |

Ports 10100 to 15000 carry each lab's own ports, HTTP labs included. On these ports an HTTP lab
answers in plain HTTP, without the lab reverse proxy and its TLS. Block the range at the
network edge (your provider's firewall or security groups). If courses need SSH or TCP access,
open only that use.

The lab reverse proxy adds no login. A lab is protected by its random address and by the login
of its image. Use images that ask for the credentials MyDocker passes to them (the course
Command field), and delete test courses that run images without a login.

## Machines with public addresses only

The installation expects a private network between the machines and a firewall at the network
edge. Without an edge firewall, on machines whose only address is public, every machine faces
the internet directly. On the blind test installation (see
[Notes](installation.md#notes)), built that way, before any host firewall:

- a lab port between 10100 and 15000 answered from the internet in plain HTTP; with an image
  that has no login, as the test course of step 8, anyone could use the lab,
- ports 2377 and 7946 of the swarm nodes and port 50000 of the manager answered from the
  internet.

These steps assume that the address in `hosts` (`ansible_host`) of each machine is the address
of its default route, with no address translation in between.

### Swarm nodes

`ufw` and `firewalld` do not fix this on the swarm nodes: Docker bypasses them for the ports it
publishes. Run the example play [`edge-firewall.yml`](examples/edge-firewall.yml) after
installation step 4:

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass edge-firewall.yml
```

On each swarm node, on the interface of the default route only, it lets in:

- swarm ports 2377/tcp, 7946/tcp+udp and 4789/udp from the swarm nodes only,
- port 50000 (manager) from the web node only,
- lab ports 10100 to 15000 from the web node only,
- nothing on port 111 (`rpcbind`, not needed by the NFS version 4 mount),
- every other port, 22, 80 and 443 included.

A systemd unit, `mydocker-edge-firewall`, adds the rules again at each boot, before Docker
starts. Docker requires the unit: if the rules cannot be added, Docker does not start on that
node, so no lab runs there without them. Do not stop or restart the unit by hand: that stops or
restarts Docker and every lab on the node. Rerunning the play is safe. To drop the play later,
for example once an edge firewall is in place, run `sudo systemctl disable
mydocker-edge-firewall` on each swarm node first: Docker then no longer requires it, and nothing
stops. The rules go at the next reboot. This removal was not tried.

Check on each swarm node:

```sh
systemctl is-active mydocker-edge-firewall                                    # active
systemctl show -p Requires --value docker | grep -o mydocker-edge-firewall     # mydocker-edge-firewall
```

Check from a machine outside your network, neither the web node nor a swarm node:

```sh
nc -z -w 5 <manager-ip> 2377 && echo open || echo closed    # closed
```

After step 5, also `nc -z -w 5 <manager-ip> 50000 && echo open || echo closed` prints
`closed` from outside, and `open` from the web node.

After step 9, with a lab running: find its port on the manager. `<lab>` is the lab's service
name, `<user id>-<course id>`; `sudo docker service ls` lists them.

```sh
sudo docker service inspect <lab> --format '{{ range .Endpoint.Ports }}{{ .PublishedPort }} {{ end }}'
```

From outside, `curl -m 5 http://<worker-ip>:<lab port>/` times out, and the lab still opens at
its `https://` address.

### Web node

The back answers on port 8080 of every address of the web node, in plain HTTP. Nothing on the
web node is published by Docker, so `ufw` works there. On the web node:

```sh
sudo ufw allow 22/tcp
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw --force enable
```

Check after step 5, when the back runs: from outside, `nc -z -w 5 <web-ip> 8080 && echo open
|| echo closed` prints `closed`, and `https://<web name>` loads.

### NFS server

Allow port 2049 from the swarm nodes only, see [NFS export](prerequisites.md#nfs-export).

### Limits

- On the blind test installation, the play ran once, after step 9, with the rules for port 111
  not yet in it. After it, from the internet, the lab port and ports 2377, 7946 and 50000 were
  closed; from the web node, the lab port and port 50000 were open; nodes stayed `Ready`, and
  labs started, stopped and kept their files. Port 4789 was not measured. Running the play at
  step 4, the lab port and web node checks above, and the web node rules were not tried.
- The current play then ran on the same machines, over the earlier version, without restarting
  Docker; a second run changed nothing. From outside, TCP ports 2377, 7946, 50000 and 111 of
  the manager and 2377 of the workers were closed (UDP not measured), and port 50000 was open
  from the web node. A rebooted worker came back `Ready`,
  with the unit started before Docker and the rules in place. With the unit forced to fail,
  the worker booted with Docker stopped, no container running, and the node `Down`; rerunning
  the play, then `sudo systemctl start docker`, brought it back `Ready`. The lab port rule was
  not measured again with this version: no lab ran.
- Students cannot reach SSH or TCP ports of their labs: the play opens the lab range to the web
  node only.
- IPv4 only. If the machines have a public IPv6 address, filter it with your provider.
- Traffic between the lab reverse proxy and the labs crosses the network between the nodes
  without encryption, here the internet. The installation has no option to encrypt it.
- To add a worker, see [Add and remove a worker](operations.md#add-and-remove-a-worker): the
  play runs before the swarm play, or the manager refuses the new worker.

## Isolating the NFS server from student containers

The export trusts the swarm nodes as root (`no_root_squash`), and labs run code you do not
control. [Installation step 4](installation.md#4-block-lab-containers-from-the-nfs-server)
blocks container traffic to the NFS server on every swarm node and shows how to check it from
inside a lab. On the reference installation, a lab reached ports 2049 and 111 of the NFS server
before this step, and neither after it. On the manager, the rule was in place before Docker
started at boot, and it stayed through a Docker restart and a reboot. With the unit forced to
fail, the manager rebooted with Docker stopped and no container running.

Keep the NFS server off any network the labs can reach by other routes.

## Secrets

- On the control machine, the generated secrets are in `group_vars/all/vault.yml` and
  `group_vars/all/grpc-tls.yml`, encrypted with `ansible-vault`. `.vault-pass` decrypts them:
  keep it out of version control, and back it up apart from the inventory.
- The lab wildcard private key is not in the vault: it is the PEM file you pass to
  `place-lab-cert.yml`. Protect and back it up like the vault password. On the swarm nodes it
  is `/etc/mydocker/labs.key`, mode 0600.
- The helper scripts print no secret. Read one with
  `ansible-vault view --vault-password-file .vault-pass <file>`.
- On the hosts, secrets are in plain files: the back configuration under
  `/etc/spring-configuration/` (database password, session signing key, SMTP password) on the
  web node, and the Docker API configuration and gRPC key under `/etc/docker-api/` on the
  manager. Give shell access to the web node and the manager to operators only.
- Lab credentials appear in the arguments of each lab's Swarm service. Any user who can run
  `docker` on the manager can read them.
- The gRPC CA key is not kept: `make-grpc-tls.sh` deletes it. To renew the certificates,
  delete `grpc-tls.yml`, run the script again, then run `centralesupelec.mydocker.web`. That
  play updates both the manager and the web node.

## Administrator accounts

Administrators are granted in the database (see
[step 6](installation.md#6-create-the-first-administrator)), then from the Admin pages by
another administrator. The identity provider grants the teacher role only, through the realm
role `teacher`.

---

Previous: [Operations](operations.md) | [Overview](index.md) | Next: [Not covered](not-covered.md)
