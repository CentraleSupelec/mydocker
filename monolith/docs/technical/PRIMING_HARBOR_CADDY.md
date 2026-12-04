# Priming the registry and Caddy certificates

**You almost certainly do not need this page.** A normal installation ships its own registry
(`registry:2`), deployed and credentialed by the install itself, and Caddy gets its certificates
from the install sequence. Nothing here has to be run for student labs or custom images to work.

This page covers the two optional priming actions that exist for installations that need them:
pointing MyDocker at a **Harbor** registry instead of the shipped one, and copying **certificates
you supply yourself** into the path Caddy reads. Harbor is off by default, for installations that
already run one or want its project and robot-account model.

Harbor is skipped unless you ask for it:

```bash
ENABLE_HARBOR=true make install
```

Without that variable the installer prints `Skipping Harbor` and moves on.

The certificate helper is only relevant when you supply your own PEM files; installations using
the certificates the install obtains or generates never need it.

## What the playbook does

`playbooks/prime_harbor_and_caddy.yml` performs three independent, optional actions. Each is
guarded, so the playbook does nothing at all unless you set the matching variables:

- create a Harbor project through the Harbor API, accepting both "created" and "already exists"
  so a rerun is harmless;
- create a robot account for that project, and hand its credentials to the tasks that follow as
  `registry_username` and `registry_password`;
- copy a certificate and private key you provide into the platform's certificate path
  (`certificate_path`, `/certs/secret/cert` by default) and roll Caddy and any Harbor services so
  they pick them up.

## Variables

Set these in `inventory/group_vars/all.yml`, or in your own inventory, when you want the
corresponding action. Names and addresses below are placeholders; use your own.

```yaml
# Where your Harbor lives, and the account allowed to administer it. Keep the password out
# of the repository: use Ansible Vault, or pass it on the command line for a single run.
registry_address: "harbor.example.org"
harbor_admin_user: "admin"
harbor_admin_password: "{{ vault_harbor_admin_password }}"

create_harbor_project: true
harbor_project_name: "mydocker"
create_harbor_robot: true
robot_name: "robot-mydocker"

# If you already hold a robot token, skip the two creation steps and supply it directly.
# registry_username: "robot$mydocker"
# registry_password: "{{ vault_registry_password }}"

# Certificates you supply yourself, copied into the platform certificate path.
caddy_cert_file_source_path: "/etc/ssl/example/fullchain.pem"
caddy_privkey_file_source_path: "/etc/ssl/example/privkey.pem"
caddy_copy_to_certificate_path: true
```

Run it on its own:

```bash
./scripts/run_ansible.sh playbooks/prime_harbor_and_caddy.yml
```

## Things that have caught people out

- The Harbor API calls are made with certificate validation disabled, because this path grew up
  around registries serving certificates generated on the host. If your Harbor has a trusted
  certificate, that is a setting worth tightening before you rely on this in a shared
  environment.
- Harbor's robot-token response shape differs between Harbor versions. If the robot account is
  created but the token never reaches the following tasks, that is where to look.
- `persist_robot_token: true` writes the token to `{{ certificate_path }}/harbor_robot_token.txt`
  with mode `0600`. It defaults to false, and then the token exists only for the duration of the
  run.
- `create_harbor_admin: true` exists for a Harbor so fresh that it has no administrator yet.
- Never commit real registry or admin credentials. Ansible Vault, or a value passed for one run,
  keeps them out of the repository.

## What a normal installation does instead

The shipped registry is reachable at `registry.<your run name>`, behind the same wildcard
certificate as the rest of the platform, with credentials generated during the install from
`registry_username` and `registry_password` in `inventory/group_vars/all.yml`. Custom lab images
built through the platform are pushed there. No priming step is involved, and
[REGISTRY_AND_TLS.md](REGISTRY_AND_TLS.md) describes how it is wired.
