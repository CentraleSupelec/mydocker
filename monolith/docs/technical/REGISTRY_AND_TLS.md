# Container registry (registry:2) and TLS strategy

Why the monolith needs a registry, how `registry:2` is wired, and how each name gets a
certificate. That last part has two shapes, and §3 is the authority on which one you are in:

- on a `nip.io` or `sslip.io` address, a **real wildcard** covers the run address, every lab
  and the registry;
- on your own domain, the fixed hostnames get real certificates and the wildcard, which covers
  the labs and the registry, stays **self-signed**, so the trust steps below are live.

## 1. Why a registry (operations, not deployment)

The platform itself runs without a registry: its images (`docker-api`, `mydockerback`,
`newdockerfront`) are built locally on the VM during `deploy_mydocker_stack.yml` and
referenced by bare tag.

A registry is needed for the **teaching workflow**: `buildDockerImage` runs Kaniko to
build a teacher's custom lab image and **pushes it to a registry**; the Swarm engine
then **pulls** that image to launch the lab. Without a registry, `buildDockerImage`
fails. `docker-api-config.yml` drives this:

- `BuildRegistryAddress: registry.<run_domain>`
- `BuildImageRepository: dev`
- `RegistryCredentials`: matched by image address (`findMatchingCredential`), injected
  as `DOCKER_REGISTRY_*` env into the Kaniko wrapper.

Built image ref: `registry.<run_domain>/dev/<name>:<buildId>`.

## 2. Architecture

```
buildDockerImage (backend -> docker-api gRPC)
        │
        ▼
   Kaniko (swarm service, on caddy-overlay)
        │  push  registry.<run_domain>/dev/<name>:<buildId>
        ▼
   Caddy :443  ──reverse_proxy──▶  registry:2  (:5000, caddy-overlay, htpasswd auth)
        ▲                                   │  data: named volume
        │  pull (same ref)                  │
   Swarm engine (dockerd on host) ──────────┘
```

**Why the domain, not `localhost:5000`:** the built image ref must resolve *identically*
for both Kaniko (a container on the overlay) and the host `dockerd` (which pulls it).
Only `registry.<run_domain>` via Caddy satisfies both — which is why docker-api defaults
to it. `localhost:5000` would be reachable by dockerd but not by the Kaniko container.

**Components (all in the monolith repo):**

- `registry:2` service in the stack: on `caddy-overlay`, data on a named volume,
  htpasswd basic-auth (it is reachable on a public-ish hostname, so auth is mandatory).
- Caddy vhost `registry.<run_domain>` → `reverse_proxy registry:5000`, reusing the
  existing cert (its SANs already include `*.mydocker-monolith-run.<base>`).
- `registry_credentials` var wired into docker-api config so Kaniko authenticates.
- Host trust so Swarm can pull (see §3).

## 3. TLS: what gets a real certificate, and when

There are two shapes, and which one you are in depends on the domain.

**A domain that ends in `nip.io` or `sslip.io`.** The platform obtains a **real wildcard**
certificate over DNS-01 and installs it where Caddy reads it, so the run address, every
generated lab address and `registry.<run_domain>` are all browser-trusted. DNS-01 is possible
without any DNS account because those services delegate the `_acme-challenge` name back to the
IP embedded in the address: the VM answers its own challenge from a throwaway responder that is
started for the two challenge zones and removed afterwards. `certificates.yml` does this, after
the stack, because obtaining a certificate ends in a Caddy reload.

**Your own domain.** There is no delegation trick available, so no wildcard is issued here. The
fixed hostnames (`run`, `cas`, `keycloak`) get real certificates from Caddy over HTTP-01, and
the wildcard, which covers the labs and the registry, stays **self-signed**. Issuing a real
wildcard for a campus domain would need a DNS provider module and an API token for the zone,
which this deployment does not ask for.

**No internet access.** With `use_letsencrypt: false`, everything uses the certificate set
generated on the VM, and every browser warns.

Whichever shape you are in, `make status` prints the issuer of each certificate, which is the
quickest way to tell them apart. A real wildcard means the sections below about trusting a
self-signed CA do not apply to your installation; the tasks that install it still run and are
harmless.

### Trusting the self-signed wildcard, when that is what you have

Because the certificate is self-signed, the host `dockerd` and Kaniko have to be told to trust
it:

- **dockerd (pull side):** the CA is installed at
  `/etc/docker/certs.d/registry.<run_domain>/ca.crt`, scoped to this one registry host, with no
  daemon restart and no global `insecure-registries`.
- **Host name resolution:** an `/etc/hosts` entry maps `registry.<run_domain>` to `127.0.0.1`,
  so `dockerd` reaches the local Caddy rather than depending on public DNS for it.
- **Kaniko (push side):** trust is arranged by the build wrapper image, which bakes the CA in.

## 4. Changes made (monolith repo)

- `playbooks/deploy_mydocker_stack.yml`:
  - `registry` service (image `registry:2`, `caddy-overlay`, named volume, htpasswd env,
    htpasswd file bind-mounted from the host).
  - Caddy vhost `registry.<run_domain>` → `reverse_proxy registry:5000`.
  - Post-deploy tasks: create the htpasswd dir **before** stack deploy (Swarm rejects a
    bind mount whose source does not exist — learned from the CAS cas-auth crash),
    generate the htpasswd file, install the CA into `/etc/docker/certs.d/…`, add the
    `/etc/hosts` entry.
- `inventory/group_vars/all.yml`: `registry_user`, `registry_password`, and
  `registry_credentials` (address + user + pass) consumed by docker-api config.

## 5. Let's Encrypt — in use, and how to keep it

`use_letsencrypt: true` is the default. Caddy provisions certificates for the fixed
hostnames over HTTP-01 and renews them itself. This section is now about operating it,
not adopting it.

**Prerequisites (infrastructure, not code) — all still required:**

1. **Public DNS** A records → the VM public IP for each fixed hostname:
   `<instance>-run`, `-cas`, `-keycloak` (`-harbor` if used).
2. **Inbound reachability** from the internet on **80** (ACME HTTP-01) and **443**.
   Port 80 is not optional: HTTP-01 validation arrives there. Host `ufw` must allow it
   (it allows 22/80/443), as must any upstream security group.
3. The **wildcard** `*.<run_domain>` cannot use HTTP-01 - see §3. On a `nip.io` or
   `sslip.io` address it is issued for real over DNS-01; on your own domain it stays
   self-signed, which is why the registry trust steps in §3 are still live there.

**Settings** (`inventory/group_vars/all.yml`):

| Variable | Meaning |
| --- | --- |
| `use_letsencrypt` | `false` reverts to the self-signed cert for everything |
| `letsencrypt_staging` | `true` = staging CA, unlimited retries, untrusted by browsers and by the backend. Refused with `auth_mode: oidc` (the default): OIDC discovery fails and the backend never starts |
| `letsencrypt_email` | Deliberately empty; set `LETSENCRYPT_EMAIL` in `.env` |
| `caddy_data_path` | Host path for Caddy's `/data` — the certificate store |

**Rate limits — the operational trap.** Let's Encrypt allows **5 duplicate certificates
per identical hostname set per rolling 7 days**. Caddy keeps issued certificates and the
ACME account key in `/data`, so that directory is what stands between a redeploy and a
fresh issuance. It is bind-mounted from `caddy_data_path` on the host precisely so it
survives:

- a `docker stack deploy` that recreates the Caddy task,
- `destroy_monolith.sh`, including `--wipe-host`,
- `docker system prune -af --volumes`.

A named volume would survive none of the three: a stack-scoped volume matches the destroy
script's removal filter, and prune collects it once the stack is down. Before the host
mount existed, the store lived in the container's writable layer and every redeploy
re-issued — which is how a single day's deploys consumed production issuances.

The wildcard certificate itself comes from lego (`playbooks/certificates.yml`), whose state
(account key, certificate, staging proof) lives in `lego_root`, `/var/lib/lego`. Keeping that
directory is what makes a reinstall renew instead of issue. `make backup` archives it, and
`make restore MODE=certs` puts it back only when its certificate covers the host's current
names. A first production issuance is preceded by an automatic staging run
(`letsencrypt_auto_staging: true`), so a broken DNS-01 path fails on staging, not against the
weekly cap.

**When iterating, use staging, under `auth_mode: cas` only.** Set `letsencrypt_staging: true`
for repeated deploy/destroy cycles and switch to prod for the final run. Under `oidc` the
deploy refuses staging (see the table above), so iterate on one VM and keep `/var/lib/lego`.
If you need to test cold-start issuance specifically, delete `caddy_data_path` by hand, on
staging.

**What LE removed** for the fixed hostnames: browser warnings and manual CA trust for
LTI consumers. The `/etc/docker/certs.d/…` CA install and the `/etc/hosts` entry still run
regardless, because on a campus domain the registry is under a self-signed wildcard. Where the
wildcard is real, they are harmless leftovers rather than load-bearing.

## 6. Verification

1. **Registry up + auth + TLS + dockerd pull — DONE (live 2026-07-01).** Verified on the
   VM: `docker login registry.<run_domain>` → Login Succeeded; `docker push` of a test
   image → all layers pushed; local delete + `docker pull` → downloaded back from the
   registry. Proves Caddy TLS (existing cert), htpasswd auth (401 without creds, 200
   with), dockerd CA trust (`certs.d`), `/etc/hosts` resolution, and push+pull.
   - Note: this required a caddy reload. The reload task was gated on the Caddyfile
     write being `changed`; a prior aborted run had already written it, so the next run
     skipped the reload and caddy served stale config (empty `200` on the new vhost). The
     reload is now unconditional after deploy.
2. **Full buildDockerImage journey — NOT yet verified.** Trigger `buildDockerImage`
   (teacher builds a custom lab image) → Kaniko builds and pushes → launch a lab that
   pulls it. Two out-of-repo unknowns gate this, both inside the sibling `docker-api`
   binary:
   - **TLS trust (§3):** whether Kaniko trusts our self-signed CA or skip-verifies.
   - **DNS resolution:** Kaniko runs as a Swarm service on `caddy-overlay`. Docker's
     embedded DNS resolves service names (e.g. `registry`) but **not** the external FQDN
     `registry.<run_domain>`; the `/etc/hosts` fix is on the host only, not in the Kaniko
     container. So Kaniko must be given a way to resolve the FQDN to Caddy (extra_hosts,
     an alias, or docker-api wiring). How docker-api handles this is not visible here.

   Both unknowns disappear under real DNS + a publicly-trusted cert (§5, Let's Encrypt):
   a resolvable FQDN with a trusted cert needs no `/etc/hosts`, no `certs.d`, no
   skip-verify. This is the strongest argument for prioritising §5 before relying on the
   custom-image workflow in production.

buildDockerImage: verified working 2026-08-25 (and the mount it depends on)
--------------------------------------------------------------------------

The teacher image-build flow was driven end-to-end against the real backend API on the
monolith VM: `POST /api/images/` (create) -> `POST /api/images/{id}/build` (trigger) ->
Kaniko build -> push. Result: build status `OK`, image
`registry.<run_domain>/dev/m3buildsmoke:2`, confirmed present in registry storage under
`docker/registry/v2/repositories/dev/m3buildsmoke/_manifests/tags/2`.

**Load-bearing: docker-api needs `/tmp` shared with the host.** docker-api unpacks each
build context to a hardcoded `/tmp/build-<id>` (no config knob), then asks the Docker
daemon over the mounted socket to bind-mount that path into the Kaniko service. The daemon
resolves bind sources on the HOST, not inside the docker-api container, so without a
shared `/tmp` every build fails with:

```
invalid mount config for type "bind": bind source path does not exist: /tmp/build-13239482880
```

`playbooks/deploy_mydocker_stack.yml` therefore mounts `/tmp:/tmp` on the docker-api
service alongside `/etc/docker-api` and `docker.sock`. Do not drop it. It is not a
meaningful privilege widening: that container already has `docker.sock`, which is
root-equivalent on the host.

Two API details worth knowing before automating against this:

- The build status enum is **`OK`**, not `SUCCESS`. A poller waiting for `SUCCESS` will
  hang until it times out.
- `wrapperScript` is **effectively mandatory**, despite being optional in the request DTO.
  The persisted entity declares it `@NotBlank`, so omitting it fails at persist time and
  surfaces as a **500**, not a validation 400:
  `ConstraintViolationException ... propertyPath=wrapperScript`.
