# Example inventory

Copy every file below into one inventory directory, keeping the folder structure. Replace the
example addresses (`192.0.2.x`) and names (`example.org`) with yours.
[Configuration reference](configuration.md) explains each value.

| File | Purpose |
|---|---|
| [`hosts`](examples/hosts) | The four machines and their groups |
| [`requirements.yml`](examples/requirements.yml) | The collection and the roles to install with `ansible-galaxy` |
| [`group_vars/all/variables.yml`](examples/group_vars/all/variables.yml) | Release versions, SMTP, registry |
| [`group_vars/docker_swarm/variables.yml`](examples/group_vars/docker_swarm/variables.yml) | NFS export, volume plugin, lab certificate paths |
| [`group_vars/docker_swarm_manager/variables.yml`](examples/group_vars/docker_swarm_manager/variables.yml) | Lab domain |
| [`group_vars/web/variables.yml`](examples/group_vars/web/variables.yml) | Web name, Keycloak, CAS turned off |
| [`make-secrets.sh`](examples/make-secrets.sh) | Generates `group_vars/all/vault.yml` and `.vault-pass` |
| [`make-grpc-tls.sh`](examples/make-grpc-tls.sh) | Generates `group_vars/all/grpc-tls.yml` |
| [`place-lab-cert.yml`](examples/place-lab-cert.yml) | Copies the lab certificate to the swarm nodes |
| [`nfs-isolation.yml`](examples/nfs-isolation.yml) | Blocks lab containers from the NFS server |
| [`edge-firewall.yml`](examples/edge-firewall.yml) | Only for machines with public addresses and no edge firewall. See [Security](security.md#machines-with-public-addresses-only) |

The two scripts create `group_vars/all/vault.yml`, `group_vars/all/grpc-tls.yml` and
`.vault-pass`. The first two are encrypted. `.vault-pass` is not: keep it out of version
control.

---

Previous: [Configuration reference](configuration.md) | [Overview](index.md) | Next: [Operations](operations.md)
