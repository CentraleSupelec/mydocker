# Architecture

Everything runs on one Ubuntu 22.04 VM, as a single-node Docker Swarm. The service boundaries
are the same as the multi-node production deployment, so the application code does not know the
difference.

## What runs

| service | role |
| --- | --- |
| Caddy | the only thing listening on the public network, ports 80 and 443 |
| frontend | the Angular interface |
| backend | Spring Boot: users, courses, permissions, container requests |
| docker-api | Go service that creates and reconciles lab containers on Swarm |
| postgres | the database, on a named volume |
| registry | `registry:2`, the image registry, published at `registry.<run address>` |
| cas | the older login service, deployed in every mode, used only when `AUTH_MODE=cas` |
| mailhog | captures outgoing mail so nothing is sent by accident |

Keycloak is the login provider a new installation gets. It runs as two plain containers
(`keycloak` and `keycloak-db`) rather than as stack services, and it is reached only through
Caddy: its own port is published on `127.0.0.1` alone, and Caddy answers 404 for the
administration console and the master realm, because they are not part of what teachers and
students use.

The volume driver runs in FS mode, so student volumes are directories on this host.

Nothing except Caddy is reachable from outside. The docker-api gRPC port in particular is
unauthenticated and is deliberately not published; the backend reaches it inside the overlay
network.

## How someone signs in

```text
browser -> Caddy -> frontend
frontend -> Keycloak  (authorization code with PKCE, on the realm's own login form)
browser -> /loginAccept?code=...  -> frontend exchanges the code for a token
frontend -> backend    (token on every call)
```

The frontend shows one button per provider named in its runtime configuration, which is
generated at install time from `auth_mode`. In CAS mode the same flow runs against CAS instead,
and the backend accepts either. Details in
[CAS_USERS_AND_LOGIN_ROUTING.md](CAS_USERS_AND_LOGIN_ROUTING.md) and
[PRIMING_CAS_KEYCLOAK_BACK.md](PRIMING_CAS_KEYCLOAK_BACK.md).

## How a lab starts

```text
student clicks Request an environment
  frontend -> backend   POST /api/docker/initGetContainer/{sessionId}
  backend               records the session, builds the container request
  backend -> docker-api gRPC getContainer (streamed)
  docker-api -> Swarm   docker service create, with the volume driver and placement labels
  Swarm -> volume       create and mount the student volume
  Swarm -> docker-api   task running, ports and address assigned
  docker-api -> backend credentials and addresses, streamed back
  backend -> frontend   the connection details the student sees
```

Each lab is published under a generated name below the run address, such as
`happy-edison.mydocker-run.example.org`, routed by Caddy. That is why the wildcard matters: see
[DNS-CONFIG.md](DNS-CONFIG.md).

## Names and certificates

Three fixed names come from `INSTANCE_NAME` and `BASE_DOMAIN`: the run address, the CAS address
and the Keycloak address. Everything else lives under the wildcard below the run address,
including every lab and the registry.

How those names get certificates depends on the domain, and is explained in
[REGISTRY_AND_TLS.md](REGISTRY_AND_TLS.md).

## Single node, production placement rules

The node is labelled as both manager and worker, with the placement labels a production cluster
uses:

```bash
docker node update --label-add role=manager --label-add role=worker \
  --label-add shared-pool=true <node>
```

Labs and platform services are therefore scheduled by the same rules as in production, and the
backend and docker-api need no single-host special case.

## Optional pieces

Harbor can replace the shipped registry, and is off unless `ENABLE_HARBOR=true`:
[PRIMING_HARBOR_CADDY.md](PRIMING_HARBOR_CADDY.md).
