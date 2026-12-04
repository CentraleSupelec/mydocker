# Running the playbooks

Reference for whoever operates the machine. The installation itself is
[../GETTING_STARTED.md](../GETTING_STARTED.md), and every option it does not cover is in
[INSTALL_FOR_TEACHERS.md](INSTALL_FOR_TEACHERS.md). This page is about driving the automation
directly: individual playbooks, the wrapper's environment, and the checks worth knowing.

Everything runs from your own machine. It connects to the VM over SSH.

## The make targets

`make` on its own lists them. They are the supported surface:

| target | what it does |
| --- | --- |
| `make init` | create `.env` from the template |
| `make preflight` | check tools, settings, DNS and ports before installing |
| `make install` | the full sequence, 30 to 45 minutes |
| `make admin USER=name [PASS=...]` | sign that account in and make it an administrator |
| `make test` | launch a real lab end to end and clean up after itself |
| `make status` | services, certificate issuers and the login provider |
| `make urls` | the addresses to open |
| `make renew` | obtain or renew the real certificate now |
| `make certs` | install the certificate generated on the VM |
| `make backup` | certificates, database and images to `~/mydocker-backups` |
| `make restore ARCHIVE=<file> [MODE=certs\|data]` | restore from one of those archives |
| `make diagnose` | collect diagnostics into `artifacts/install_check.tgz`, to send privately when asking for help |
| `make lint` | syntax-check the playbooks |

## Running one playbook

```bash
./scripts/run_ansible.sh playbooks/deploy_mydocker_stack.yml
./scripts/run_ansible.sh --check playbooks/post_deploy.yml
./scripts/run_ansible.sh playbooks/certificates.yml -e letsencrypt_staging=true
```

Flags before or after the playbook path are both forwarded, including the ones that take a
separate value (`-e`, `-l`, `-t`, `--tags`, `--skip-tags`, `--start-at-task`). With no argument
at all, the wrapper runs the whole install sequence, which is what `make install` does.

The wrapper creates its own virtualenv, installs the pinned requirements, and installs the
pinned Ansible collections into a path belonging to this repository, so a second checkout
cannot overwrite them.

## The install sequence

`scripts/run_ansible.sh` runs these in order. Knowing the order is usually enough to work out
where a failure happened:

1. `bootstrap_system.yml` - packages, users, host preparation
2. `install_docker.yml`
3. `init_swarm.yml` - single node, labelled as both manager and worker
4. `deploy_certificates.yml` - the certificate generated on the VM, or the one you supplied
5. `deploy_harbor.yml` - only when `ENABLE_HARBOR=true`, off by default
6. `deploy_keycloak.yml` - ends immediately when `enable_keycloak` is false
7. `deploy_mydocker_stack.yml` - builds the application images and deploys the stack
8. `certificates.yml` - the real certificate, after the stack, because it ends in a Caddy reload
9. `post_deploy.yml` - health checks, public routes
10. `test_installation.yml` - smoke test, skipped with `SKIP_SMOKE=true`

## Environment

`.env` holds the connection and site settings, and the wrapper injects them. The ones that
change behaviour rather than values:

| variable | effect |
| --- | --- |
| `USE_SSH_KEY=true` | authenticate with a key instead of `SSH_PASS` |
| `INSECURE_SSH=true` | accept an unknown host key, for a VM you have never connected to |
| `ENABLE_HARBOR=true` | include Harbor, see [PRIMING_HARBOR_CADDY.md](PRIMING_HARBOR_CADDY.md) |
| `ENABLE_KEYCLOAK=false` | skip Keycloak, only sensible together with `AUTH_MODE=cas` |
| `AUTH_MODE=cas` | fall back to the older login path, see [CAS_USERS_AND_LOGIN_ROUTING.md](CAS_USERS_AND_LOGIN_ROUTING.md) |
| `SKIP_SMOKE=true` | finish the install without the smoke test |
| `LETSENCRYPT_STAGING=true` | practice certificates, no meaningful rate limit, not trusted. Only with `AUTH_MODE=cas`: under `oidc` the backend never starts, and preflight and the install refuse it |

Values in `inventory/group_vars/all.yml` are the defaults behind all of this, and they are what
the playbooks actually read. An extra variable on the command line outranks them.

## Which version gets installed

An installation does not download a release. It clones the public MyDocker repository and builds
the backend, front end and docker-api from source, so the version installed is whichever commit
that clone lands on.

`mydocker_commit` in `inventory/group_vars/all.yml` decides it. Set to a commit, every install
builds that exact code. Left empty, the clone follows `mydocker_branch` (`main`), which is synced
from the component repositories daily, so two installs a day apart can build different code and
nothing afterwards says which one a host runs.

Every install records what it actually built:

```bash
sudo cat /var/lib/mydocker/mydocker-source.sha    # on the VM: "<requested ref> <resolved sha>"
```

It needs `sudo`: `/var/lib/mydocker` is `0750 root`, so a plain read fails in a way that looks
like the file is missing. The install prints the same line while it runs, saying whether it was
pinned or floating.

To move to a newer version, install it before adopting it:

```bash
git ls-remote https://github.com/centralesupelec/mydocker.git main   # the head you intend to take
```

Put that SHA in `mydocker_commit`, run `make install`, check the site and `make test`, and read
the record back to confirm the host built what you asked for. The component version numbers next
to it in `all.yml` are image tags applied to whatever compiled; they do not answer this question.

## Checking a running installation

```bash
make status
make urls
curl -o /dev/null -w '%{http_code}\n' https://<your run address>
```

The last one is not optional after any front end rebuild. The front end is served by a
development server that keeps answering while its build is broken, so the container stays
healthy and the site returns 404. A green playbook run does not prove the site is served.

On the VM itself:

```bash
docker service ls                     # the stack
docker ps --filter name=keycloak      # Keycloak runs as containers, not stack services
docker service logs mydocker_backend --tail 100
```

## Removing an installation

```bash
./scripts/destroy_monolith.sh --dry-run
./scripts/destroy_monolith.sh --wipe-host --prune -y
```

It keeps `/data/caddy` under every option, because that directory holds the ACME account key.
It does not remove the source checkout under `/tmp` or the staged-source record under
`/var/lib/mydocker`, so a run that is meant to be a cold start has to remove those by hand.
The image build contexts in `/var/lib/mydocker/contexts` are the exception: `--wipe-host`
empties that folder along with the database, since the zips are useless without the image
records that name them.

Keep `/var/lib/lego` unless you specifically want to test a first issuance: it holds the account
key and the current certificate, and deleting it spends one of five weekly issuances for those
names.

## Further reading

- [ARCHITECTURE.md](ARCHITECTURE.md) - what runs where, and how a lab launch flows through it
- [REGISTRY_AND_TLS.md](REGISTRY_AND_TLS.md) - the image registry and how certificates are issued
- [DNS-CONFIG.md](DNS-CONFIG.md) - the names, and the three ways to make them resolve
- [PRIMING_CAS_KEYCLOAK_BACK.md](PRIMING_CAS_KEYCLOAK_BACK.md) - creating accounts in either provider
- [WHEN_YOUR_ADDRESS_CHANGES.md](WHEN_YOUR_ADDRESS_CHANGES.md) - repairing an installation whose IP moved
