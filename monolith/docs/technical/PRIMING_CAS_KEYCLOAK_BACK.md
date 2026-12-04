PRIMING CAS, Keycloak & Backend Admin
====================================

Purpose
-------
This document explains optional priming steps to create admin/user accounts in CAS
and Keycloak (toy-project flow) and to assign the admin role to a backend user via
Postgres. All tasks are optional and guarded; nothing runs unless variables are set.

Example variables (toy values; replace in your inventory)
-------------------------------------------------------

```
# These priming variables live in `inventory/group_vars/priming.yml` by default
# CAS (if your CAS exposes an API endpoint for user creation)
create_cas_admin: true
cas_api_url: "https://mydocker-monolith-cas.example/api/users"
cas_admin_username: "casadmin"
cas_admin_password: "Mellon"

# Keycloak (see the note below: this playbook no longer creates Keycloak users)
keycloak_api_base: ""
keycloak_admin_user: "admin"
keycloak_admin_password: "admin123"
keycloak_realm: "master"
keycloak_create_username: "kc-admin"
keycloak_create_password: "Mellon"

# Backend admin role assignment
create_back_admin: true
back_admin_username: "casadmin"

```

How it behaves
--------------
- `create_cas_admin`: posts a JSON user to `cas_api_url` (status codes 200/201/409 accepted). This is intentionally generic because CAS deployments vary; provide the real CAS API URL in inventory.
- Keycloak accounts: **no longer primed here.** `playbooks/deploy_keycloak.yml` now owns
  the realm, the client and the users, and applies them on every run. Nothing here should create a
  Keycloak account: two owners for the same accounts is how an address change becomes unrecoverable.
  Realm users are listed in `keycloak_users` in `inventory/group_vars/all.yml`.
- `create_back_admin`: two steps. First it **logs `back_admin_username` into CAS for real**
  (CAS REST: ticket-granting ticket -> service ticket -> backend `/api/auth/cas/<ST>`), because
  the backend creates a user row only on a successful login and exposes no API to create one.
  Then it adds a `ROLE_ADMIN` row in `users_roles` for that user, keeps its other roles, and
  prints the roles it ends with. Running it again changes nothing. The login step is what makes
  this work on a fresh install; before it existed the SQL found no user on a new host.
- **`back_admin_username` must be an account that exists in `cas_users`** (`group_vars/all.yml`).
  A username CAS does not know cannot log in, so no row is ever created and the promotion can
  never match - it is not a matter of waiting for someone to log in. The default is `casadmin`,
  which is in the shipped `cas_users` list. If you change one, change the other.
- Set `provision_back_admin_via_cas: false` to skip the login and do the SQL only (useful when
  the row already exists and CAS is unavailable).

Running
-------

```bash
ansible-playbook -i inventory/monolith.yml playbooks/prime_cas_keycloak_back.yml -l mydocker -b
```

Notes & caveats
---------------
- CAS installations differ; if your CAS does not provide a simple REST API for user creation,
  you may need to create users via Keycloak or via the backend's registration endpoint.
- The Postgres SQL run in `create_back_admin` expects a Postgres container whose `docker ps` name
  contains `postgres`. Adjust the container detection command if your setup differs.
- These tasks are designed for toy-project priming and convenience, not production security.
- See `inventory/group_vars/mydocker.yml` for the default flags and example values; toggle
  `create_cas_admin` and `create_back_admin` to control what runs.
- The Harbor flags in that file (`create_harbor_project`, `create_harbor_robot`,
  `create_harbor_admin`) default to `false`: Harbor is opt-in and the shipped registry is
  `registry:2`. Enable them only together with a real `registry_address`, or
  `prime_harbor_and_caddy.yml` fails on name resolution against the placeholder.

Verified end-to-end 2026-08-25
------------------------------

The full bootstrap was driven live on the monolith VM. What to expect, and the two
things that trip people up:

**1. Log in as the user FIRST, then prime.** The backend creates the user row on first
CAS login (JIT provisioning), so priming a username that has never logged in reports
`(0 rows)` and silently does nothing. The success signal is `ROLE_ADMIN` in the roles line
(`INSERT 0 1` the first time, `INSERT 0 0` on a rerun):

```
TASK [Report backend admin SQL result]
"msg": "backend admin SQL output: INSERT 0 1\n username | roles ...\n casadmin | ROLE_ADMIN,ROLE_TEACHER,ROLE_USER\n(1 row)"
```

**2. Booleans passed with `-e` are STRINGS.** ansible-core 2.21 requires a `when:` to
evaluate to a real boolean, and `-e create_back_admin=true` arrives as the string
`"true"`. Every `create_*` conditional in the playbook therefore ends in `| bool`; do not
remove it. Without it the run fails with `Conditionals must have a boolean result` - and
it fails asymmetrically, so a conditional that also tests `ansible_check_mode` gets
coerced by the `and` and works, while the plain one right after it blows up.

Invocation used:

```bash
ansible-playbook -i inventory/monolith.yml playbooks/prime_cas_keycloak_back.yml \
  -l mydocker -b -e create_back_admin=true -e back_admin_username=casadmin
```

Confirm the result, and that role separation actually took effect:

```sql
select u.id, u.username, r.name from users u
  left join users_roles ur on ur.user_id = u.id
  left join roles r on r.id = ur.role_id order by u.id;
```

Live check: `GET /api/user?search=&roles=ROLE_USER` returns 200 for the admin and 403 for
a plain user. The role hierarchy is `ROLE_ADMIN > ROLE_TEACHER > ROLE_USER`, so an admin
also reaches TEACHER-gated endpoints (image creation, user search).

Known limitation: promoting OTHER users from the admin UI does not work for CAS-created
accounts
--------------------------------------------------------------------------------------

`PUT /api/user/{id}` is the promote-others path, but its `UpdateUserDto` applies `@Email`
to both `email` and `username`, while CAS usernames are bare (`casteacher`, not an
address). Sending the user's real CAS identity returns **400** and changes nothing;
sending an email-format username succeeds (**200**) but rewrites `username`, which is the
CAS login key - so the account can no longer log in.

Until that validation is relaxed in the backend, promote additional admins/teachers the
same way as the first one: re-run this playbook with `back_admin_username` set to the
target user (after they have logged in once). Adjust the SQL if you need ROLE_TEACHER
rather than ROLE_ADMIN.

Verified end-to-end 2026-09-01
------------------------------

On a freshly wiped and redeployed host:

```
"msg": "admin CAS login: LOGIN_OK: row provisioned for casadmin"
"msg": "backend admin SQL output: UPDATE 1"
```

Re-running produced the same result, so the pair is idempotent. Before this change the same
playbook on the same host reported `UPDATE 0`, because the shipped `back_admin_username`
(`admin`) was not a CAS account and therefore could never have a backend row.
