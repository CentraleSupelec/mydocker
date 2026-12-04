# CAS authentication and login routing (monolith)

**This page describes the CAS mode, which is not what a new installation gets.** MyDocker ships
`AUTH_MODE=oidc` and signs people in through Keycloak; CAS stays deployed and reachable behind
the flag, so setting `AUTH_MODE=cas` in `.env` and redeploying moves an installation onto the
path described here. For the default path, and for creating accounts in either provider, read
[PRIMING_CAS_KEYCLOAK_BACK.md](PRIMING_CAS_KEYCLOAK_BACK.md).

This document explains the CAS login path in the monolith deployment, the three
changes that made end-to-end SSO work, and how to operate the CAS user store.

It covers:

- what was broken and what triggered the change,
- how the fix works (Caddy SPA fallback, CAS JSON service registry, CAS file-based
  user store, service-registry dedup),
- pitfalls when you redeploy or update,
- the operating procedure for the CAS user file (adding/removing users).

## 1. The login path

```
browser ── https://<run-domain>/ ──▶ Caddy ──▶ frontend (Angular)
   │                                                   │
   │  user clicks "login" ──▶ redirect to CAS login    │
   ▼                                                    ▼
CAS (https://<cas-domain>/cas/login)  authenticates the user against its
   │  configured authentication handler (now: file-based user store)
   │
   │  on success, CAS redirects the browser back to the registered "service":
   ▼
https://<run-domain>/loginAccept?ticket=ST-...
   │
   │  Caddy routes this to the frontend; Angular boots, reads ?ticket, and
   ▼  calls the backend to validate the ticket and establish a session.
backend ──▶ CAS /cas/p3/serviceValidate ──▶ session
```

Two independent things must hold for this to work:

1. **CAS must issue a service ticket for the `/loginAccept` URL.** CAS 7 refuses to
   mint a ticket for a service it does not have registered. The service must be
   present in CAS's *service registry*.
2. **The front door must serve the Angular app for `/loginAccept`.** That path is a
   client-side Angular route, not a real file, so the frontend server has to return
   `index.html` for it (SPA deep-link fallback). Otherwise the browser gets a 404
   and never runs the code that consumes the ticket.

## 2. What triggered this work

The installation smoke test (`playbooks/test_installation.yml` →
`playbooks/tasks/test_sso_flow_tasks.yml`) drives the full chain: request a CAS
TGT, request a service ticket for `/loginAccept`, then present that ticket to the
frontend. It kept failing (`sso_smoke_ok: False`), and the failure *moved* as each
layer was fixed, which made it look like "CAS is still stuck":

1. **CAS returned HTTP 500 "Unauthorized" for the service-ticket request.** Live
   diagnosis (CAS startup log) showed:
   `Loaded [0] service(s) from [InMemoryServiceRegistry]`. CAS was using its default
   in-memory registry — always empty on restart — and never read the JSON service
   files mounted at `/etc/cas/services`. `/loginAccept` was therefore an unregistered
   service, so CAS refused to issue a ticket. This was fixed by pointing CAS at the
   JSON registry (see 3.2); CAS then logs
   `Loaded [N] service(s) from [EmbeddedResourceBasedServiceRegistry]` and issues a
   real `ST-...` (verified live: TGT `201`, ST request `200`).
2. **The frontend returned `404 Cannot GET /loginAccept`.** With CAS fixed, the
   ticket was valid but the front door had no route for the deep link. `GET /`
   returned `200` (Angular index) while `GET /loginAccept` returned an Express-style
   `404` — i.e. no SPA fallback. This breaks *real* login too, not just the smoke
   test, because CAS redirects a real browser to `/loginAccept?ticket=`. Fixed by a
   Caddy rewrite (see 3.1).
3. **Authentication was a single hardcoded account.** CAS was configured with
   `CAS_AUTHN_ACCEPT_USERS=cassuser::Mellon` — the built-in *static* handler, one
   account, meant for demos and explicitly "MUST be removed prior to production" per
   the CAS docs. Replaced with a file-based user store (see 3.3).

## 3. The changes

All three live in `playbooks/deploy_mydocker_stack.yml` (plus one var + one
template). They take effect only on a **full stack redeploy** — see Pitfalls.

### 3.1 Caddy SPA deep-link fallback

In the run-domain vhost (`deploy_mydocker_stack.yml`, the `handle { ... }` block):

```caddyfile
handle {
  @spa {
    not path_regexp \.[a-zA-Z0-9]+$
  }
  rewrite @spa /
  reverse_proxy frontend:4200
}
```

Any request path without a file extension (e.g. `/loginAccept`, `/dashboard`) is
rewritten to `/` before proxying, so the frontend serves `index.html` and the
Angular router resolves the route client-side. The browser's address bar keeps the
original path and its `?ticket=` query (the rewrite is internal to Caddy, not a
redirect), so Angular still sees `/loginAccept?ticket=...`. Asset requests
(`*.js`, `*.css`, `*.png`, ...) keep their real path and are served normally.

> This is a proxy-side workaround. The proper long-term fix is a catch-all route in
> the frontend image's own web server (in the `newdockerfront` repo). The Caddy
> rewrite is here because that image is out of the monolith's scope and this unblocks
> login without rebuilding it.

### 3.2 CAS JSON service registry

On the `cas` service (env), so CAS reads the mounted JSON service files instead of
the empty in-memory registry:

```yaml
CAS_SERVICE_REGISTRY_CORE_INIT_FROM_JSON: "true"
CAS_SERVICE_REGISTRY_JSON_LOCATION: "file:/etc/cas/services"
```

The `/loginAccept` service definition is rendered from
`templates/cas_service_loginAccept.json.j2` to
`{{ certificate_path }}/services/1001-mydocker-monolith-loginAccept.json`, which is
bind-mounted into CAS at `/etc/cas/services`. The JSON service-registry module ships
in the `apereo/cas:7.0.1` image (confirmed live), so no custom image build is
needed.

### 3.3 CAS multi-user credential list

CAS authenticates against a list of accounts instead of one hardcoded account. On
the `cas` service (env):

```yaml
CAS_AUTHN_ACCEPT_USERS: "{{ cas_users | join(',') }}"
```

This uses CAS's built-in (core) *accept* handler, which takes a comma-separated list
of `username::password` pairs. The list is managed in the `cas_users` variable
(see 4) and joined into the env value at render time.

**Why not the file/CSV store?** CAS's on-disk file/CSV and JSON account stores
(`cas.authn.file.*` / "Permissive Authentication") are provided by module
`cas-server-support-generic`, which is **not bundled in the `apereo/cas:7.0.1`
image** — verified live: setting `CAS_AUTHN_FILE_FILENAME` registered no file
handler, CAS kept the core accept handler, and the war contains no generic module.
(Note this differs from the JSON *service registry* module, which *is* bundled — see
3.2. The image ships a specific module set; do not assume a module is present.) A
real on-disk user store therefore requires building a CAS overlay image that adds
`cas-server-support-generic` and switching to `cas.authn.file.*`. The accept-list
above is the no-build option chosen for the monolith.

**Trade-off:** these credentials are visible in `docker service inspect` and CAS
logs the accept handler as not-for-production. Acceptable on the monolith/test host;
for production, build the overlay image and use a hashed on-disk file.

### 3.4 Service-registry dedup

CAS keys the service registry by numeric service `id`. Two files sharing an `id`
collide, and CAS keeps only one — so which definition wins is load-order dependent
(nondeterministic across restarts). The host directory had accumulated stray files
(a leftover permissive `".*"` service reusing id `1001`, an `example-org` sample),
so CAS's loaded set was both nondeterministic and included a `".*"` service that
authorises *every* URL — a security hole. A cleanup task now removes any `*.json` in
the registry dir except the managed `loginAccept` file, so the loaded registry is
deterministic and minimal.

## 4. Operating the CAS user store

**Source of truth: the `cas_users` variable in `inventory/group_vars/all.yml`.**

```yaml
cas_users:
  - "cassuser::Mellon"
  - "alice::s3cret"
  - "bob::hunter2"
```

Format: one `username::password` entry per list item. At deploy time these are
joined with commas into `CAS_AUTHN_ACCEPT_USERS` (the value CAS's accept handler
parses is a comma-separated list of `::`-separated pairs). Use `::` between user and
password — a password may contain a comma, but not `::`.

Passwords are plaintext and end up in the CAS service's environment (visible via
`docker service inspect mydocker_cas`). Acceptable for the monolith / test host. For
production, build the overlay image (3.3) and use a hashed on-disk file with a CAS
password encoder; do not ship plaintext credentials.

### To add or remove a user

1. Edit `cas_users` in `inventory/group_vars/all.yml`.
2. Redeploy the stack (see below). `CAS_AUTHN_ACCEPT_USERS` is part of the CAS
   service spec, so `docker stack deploy` recreates the CAS task with the new list
   automatically — no separate restart needed. (A CAS restart drops SSO sessions;
   see Pitfalls.)
3. `cassuser::Mellon` is intentionally kept in the default list so the SSO smoke test
   (which logs in as `cassuser`/`Mellon`) keeps passing. Remove it once real users
   exist and you no longer want the demo account.

An annotated example is at `playbooks/templates/cas_users.example.txt`.

## 5. Pitfalls when you redeploy / update

- **Config changes only apply on a full `deploy_mydocker_stack.yml` rerun.** The
  CAS env, the mounts, and the Caddyfile are part of the stack spec / host files
  written by that playbook. Re-running only `test_installation.yml` (the smoke test)
  will **not** pick them up and will reproduce the previous result. This is the
  single most common source of "I fixed it but it still fails."
- **CAS and Caddy only read their config at (re)start.** CAS reads the JSON service
  registry at startup; caddy-docker-proxy re-parses the base Caddyfile only on a
  container event. The playbook force-restarts each when its input changed
  (`caddyfile_write_result`, `cas_service_write_result`, `cas_service_cleanup`). The
  user list is a service-spec env var, so `docker stack deploy` recreates CAS on
  change with no force needed. If you change config out of band, restart the
  service: `docker service update --force mydocker_cas` / `... mydocker_caddy`.
- **A CAS restart drops SSO sessions.** The ticket registry is in-memory
  (`Runtime memory is used ... Tickets ... will be LOST when the web server is
  restarted`). Any redeploy that restarts CAS logs users out; they must re-login.
- **Keep `base_domain` and `postgres_password` consistent across runs.** A full
  `docker stack deploy` re-renders every service. If you run the playbook directly
  (bypassing `run_ansible.sh`/`.env`) and pass different values, you will change the
  backend/postgres specs and can break the backend↔DB connection (Postgres only
  honours `POSTGRES_PASSWORD` on first init; the backend then connects with the
  wrong password). The deployed values are the `base_domain` and the DB password
  from `.env`; pass the same ones or use the wrapper.
- **Swarm bind mounts need a pre-existing source (historical note).** An earlier
  file-based attempt bind-mounted a host dir that a post-deploy task created *after*
  `docker stack deploy`. Swarm does not auto-create bind sources — it *rejects* the
  task — so CAS crash-looped until the dir existed. The current design has no such
  mount (the user list is an env var). If you add a bind mount to any service,
  create its host source **before** the stack deploy, not after.
- **Do not reintroduce duplicate service ids or a permissive `".*"` service.** The
  dedup task keeps only the managed `loginAccept` file. A `".*"` service authorises
  every URL and defeats the point of the registry.
- **The SPA rewrite assumes extension-less = app route.** A client route containing a
  dot (rare in Angular) would be treated as an asset and not rewritten. Adjust the
  `path_regexp` matcher if you add such routes.
```
