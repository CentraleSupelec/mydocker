# Not covered

These options exist in the code but were not tested by the reference installation.

## Autoscaling and worker provisioning on OpenStack

Needs `deployment_enabled: true`, OpenStack credentials and a Terraform state. The reference
installation uses a fixed set of workers.

## Ceph RBD storage

Needs `enable_ceph: true` and a Ceph cluster. The reference installation uses NFS.

## CAS login

The collection defaults log in through CentraleSupelec's CAS. The reference installation
turns CAS off.

## Other OpenID Connect providers

Not supported yet: the back requires Keycloak-shaped tokens (`realm_access.roles`, `azp`).

## SSH and TCP access to labs

The reference test course is a web desktop reached over HTTPS. SSH and other TCP ports of a lab
were not tested.

## Image builds

Building course images inside MyDocker needs a registry. Not tested.

## High availability

One manager and one web node. See [Limits of this installation](architecture.md#limits-of-this-installation).

---

Previous: [Security](security.md) | [Overview](index.md)
