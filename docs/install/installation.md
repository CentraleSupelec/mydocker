# Installation

Each step ends with a check. Do not go to the next step until the check passes. A green
Ansible run is not proof: a play can finish without error while a service is down.

Have the [prerequisites](prerequisites.md) ready before step 1. Run every command from the
inventory directory.

## 1. Prepare the control machine

1. Create a Python environment for Ansible. Run `python3 --version`.

    - Python 3.9, 3.10 or 3.11:

        ```sh
        python3 -m venv ~/mydocker-ansible
        ```

    - Any other version, or `venv` fails with "ensurepip is not available": get Python 3.11
      with `uv`, which installs it in your home directory:

        ```sh
        curl -LsSf https://astral.sh/uv/install.sh | env UV_NO_MODIFY_PATH=1 sh
        ~/.local/bin/uv venv --clear --python 3.11 --seed ~/mydocker-ansible
        ```

        The installer prints where it put `uv`; use that path if it is not `~/.local/bin`.
        `--clear` replaces what a failed `python3 -m venv` left behind.

2. Install Ansible in it:

    ```sh
    ~/mydocker-ansible/bin/pip install "ansible-core~=2.15.0" netaddr==1.2.1
    export PATH=~/mydocker-ansible/bin:$PATH
    ```

    Run the `export` line again in every new terminal.

3. Create an inventory directory and copy every file of the [examples](examples.md) into it.
4. Install the collection and the roles it uses:

    ```sh
    ansible-galaxy install -r requirements.yml --force
    ```

5. Edit `hosts` and every file under `group_vars/` with your addresses, names and accounts.
   [Configuration reference](configuration.md) lists every value.

    Ansible connects as `ansible_user` with your default SSH key or the keys loaded in
    `ssh-agent`. For another key, add `ansible_ssh_private_key_file: ~/.ssh/<key>` to
    `group_vars/all/variables.yml`.

6. Generate the secrets. `<manager-ip>` is the manager address the web node uses:

    ```sh
    bash make-secrets.sh .
    bash make-grpc-tls.sh . <manager-ip>
    EDITOR=nano ansible-vault edit --vault-password-file .vault-pass group_vars/all/vault.yml
    ```

    The last command opens the file in the `nano` editor. Replace `CHANGE_ME` with your SMTP password, or with `""` if your relay needs
    no login (see [SMTP](configuration.md#smtp)). Save and quit. Keep `.vault-pass` out of
    version control. From now on, every Ansible command needs `--vault-password-file
    .vault-pass`.

Check:

```sh
ansible all -i hosts --vault-password-file .vault-pass -m ping
```

All four machines answer `pong`.

## 2. Put the lab certificate on the swarm nodes

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass place-lab-cert.yml \
  -e lab_cert=/path/to/fullchain.pem -e lab_key=/path/to/privkey.pem
```

Check: `/etc/mydocker/labs.crt` and `/etc/mydocker/labs.key` exist on the manager and on each
worker.

## 3. Install Docker, the swarm and the volume plugin

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass centralesupelec.mydocker.swarm
```

This play installs Docker on the manager and the workers, mounts the NFS export on
`/mnt/mydocker-fs`, creates the ready marker on the export, installs the volume plugin, creates
the swarm, and starts the lab reverse proxy. Before the reverse proxy, it checks the lab
certificate and key of step 2. It stops if they are not a usable pair on a node (mismatched,
encrypted key, unreadable file), or if they are missing on every node that runs the reverse
proxy, see [Troubleshooting](operations.md#troubleshooting).

The play installs many packages from the Ubuntu mirror. The largest set is Ceph, about 300 MB
(77 packages) per swarm node, installed even with `enable_ceph: false`. A download error
(`Failed to fetch`, `503 Service Unavailable`) can hit any package. Run the play again; if the
errors repeat, point `/etc/apt/sources.list` on the nodes at another Ubuntu mirror, then run it
again. The blind test installation failed four times on mirror errors and finished after a
mirror change; the failed runs did no harm. If a worker fails with "has no attribute
'docker_worker_join_token'", the real error is the manager's, earlier in the output.

Check on the manager:

```sh
sudo docker node ls                # three nodes, all Ready
sudo docker service ls             # caddy_server 2/2, caddy_controller 1/1
sudo docker node inspect --format '{{ .Description.Hostname }} {{ .Spec.Labels }}' \
  $(sudo docker node ls -q)
```

Each worker must carry the labels `shared-pool:true` and `caddy_server:true`. Without
`shared-pool`, labs stay pending with "no suitable node".

`caddy_controller` configures the lab reverse proxy. Without it, the addresses of new labs do
not answer.

Check on the manager and each worker:

```sh
findmnt /mnt/mydocker-fs           # the NFS export, not the local disk
sudo docker plugin ls              # centralesupelec/mydockervolume:latest, enabled
sudo docker plugin inspect -f '{{ .PluginReference }}' centralesupelec/mydockervolume
                                   # docker.io/centralesupelec/mydockervolume:v1.4.0
```

`docker plugin ls` always shows `latest`: the plugin is installed under that name. The second
command shows the tag really installed, the one set in `docker_swarm_volume_plugin`.

## 4. Block lab containers from the NFS server

Labs run code you do not control, and the export trusts the swarm nodes as root. Without this
step, a lab can reach the NFS server.

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass nfs-isolation.yml
```

The play adds a rule to Docker's `DOCKER-USER` chain on each swarm node. It filters container
traffic only; the node's own mount keeps working. A systemd unit adds the rule at boot, before
Docker starts, and never removes it. Docker requires the unit: if the rule cannot be added,
Docker does not start on that node, so no lab runs without it. See
[Troubleshooting](operations.md#troubleshooting).

Do not restart `mydocker-nfs-isolation` by hand: Docker requires it, so a restart of the unit
restarts Docker and stops every lab on the node. Rerunning the play is safe.

Check on the manager and each worker:

```sh
systemctl is-active mydocker-nfs-isolation          # active
systemctl show -p Requires --value docker | grep -o mydocker-nfs-isolation   # mydocker-nfs-isolation
sudo iptables -S DOCKER-USER                        # -A DOCKER-USER -d <nfs-ip>/32 -j DROP
```

After step 9, check from inside a running lab. `<lab>` is the lab's service name,
`<user id>-<course id>`. Find the worker that runs it, on the manager:

```sh
sudo docker service ps <lab> --filter desired-state=running --format '{{ .Node }}'
```

Then, on that worker:

```sh
c=$(sudo docker ps -q -f label=com.docker.swarm.service.name=<lab>)
echo "$c" | wc -w                                   # 1
pid=$(sudo docker inspect -f '{{ .State.Pid }}' "$c")
sudo nsenter -t "$pid" -n timeout 5 bash -c '</dev/tcp/<web-ip>/443'; echo $?   # 0
sudo nsenter -t "$pid" -n timeout 5 bash -c '</dev/tcp/<nfs-ip>/2049'; echo $?  # 124
```

The first test proves the check works: the lab reaches the web node. The second must time
out (exit code 124): the rule drops the traffic. Exit code 0 means the lab reaches the NFS
server. Any other code means the check itself failed.

Machines with public addresses and no edge firewall: run `edge-firewall.yml` now and protect
the web node, see
[Machines with public addresses only](security.md#machines-with-public-addresses-only). Some of
its checks wait for steps 5 and 9.

## 5. Install the web node and the Docker API

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass centralesupelec.mydocker.web
```

This play installs the Docker API on the manager, then PostgreSQL, the back, the front and
nginx on the web node, with the Let's Encrypt certificate. It also checks that the back trusts
the lab certificate: it fails if `https://mydocker-trust-probe.<lab domain>` presents an
untrusted chain. Do not set `test_connection_disable_ssl_validation: true` to get past it: that
turns off the back's certificate check of every lab. Fix the cause instead, see
[Troubleshooting](operations.md#troubleshooting).

On the first run, the play checks for `sentry-cli` and prints one red error:
`command -v sentry-cli >/dev/null 2>&1` with `"rc": 127`, then `...ignoring`. It then installs
`sentry-cli` from `sentry.io`, see [Network flows and ports](architecture.md#network-flows-and-ports).
The error is expected; a later run does not show it.

Check on the manager:

```sh
systemctl is-active thuv-docker    # active
```

Check on the web node:

```sh
systemctl is-active thuv nginx     # active, active
systemctl is-enabled thuv nginx    # enabled, enabled
sudo journalctl -u thuv -n 50      # no stack trace, no restart loop
```

Then open `https://<web name>`: the login page loads with a valid certificate.

If the play failed once, nginx can stay stopped after a later green run. Start it with
`sudo systemctl restart nginx`.

If the play fails on `Pull rsync image` with "Permission denied", see
[Troubleshooting](operations.md#troubleshooting).

Then add the hook that reloads nginx after each web certificate renewal, see
[Web certificate renewal](operations.md#web-certificate-renewal).

## 6. Create the first administrator

The identity provider gives the teacher role; only an administrator gives the administrator
role, and a fresh installation has none.

1. Log in once through the web interface with the account that will be administrator. This
   creates its user.
2. On the web node, give it the administrator role:

    ```sh
    sudo -u postgres psql thuv -c "INSERT INTO users_roles (user_id, role_id)
      SELECT u.id, r.id FROM users u, roles r
      WHERE u.username = '<username>' AND r.name = 'ROLE_ADMIN';"
    ```

3. Log out and log in again.

Use an account that also has the `teacher` realm role: step 8 creates a course with it.
`psql` may print "could not change directory"; it is harmless.

Check: the Admin pages list Clusters, Compute types and Users. A teacher already sees an admin
link, for courses, before this step; only an administrator sees these three entries.

## 7. Register the cluster

A fresh installation has no cluster.

1. Admin > Clusters > Create: a name, Go address = the manager address you gave
   `make-grpc-tls.sh`, port `50000`.
2. Restart the back. Cluster changes take effect only after a restart:

    ```sh
    sudo systemctl restart thuv
    ```

Use the manager address, not a host name. The back must resolve the Go address, and it must
appear in the manager's certificate.

Check: `sudo journalctl -u thuv -n 100` on the web node shows no gRPC error.

## 8. Create a compute type and a test course

A fresh installation comes with the compute types `CPU`, `GPU` and `GPU (DGX)`. They use Ceph
storage and no cluster, so they cannot run labs here.

1. Admin > Compute types > Create: a name, for example `CPU (NFS)`, storage `NFS`, cluster =
   the cluster from step 7. Leave Technical identifier empty. The form can then show an error:
   reload the Compute types page, the type is in the list. Do not create it again.
2. Admin > Courses, create a course. On the first tab:
    - a title,
    - a description (marked `*`, required),
    - status `READY`, so that students can join,
    - Add a session: a title, a number of students, a start date and time, an end date and
      time. All are required, and a course cannot be created without a session. Type dates as
      `DD/MM/YYYY`, even in the English interface. While a value is missing, Create the course
      stays greyed out, with no message.
3. On the Technical information tab:
    - image: a stock image is enough, for example `linuxserver/webtop:ubuntu-xfce`,
    - Add a port: title `Desktop`, connection type `HTTP`, port `3000`, Required ticked,
    - Command: clear it. The form fills it with `{{USERNAME}} {{PASSWORD}}`, which only images
      built for MyDocker accept; a stock image exits at once and restarts in a loop,
    - compute type: the one from 1. The stock types have no cluster, and a lab on them fails,
    - 2 vCPU, 4 GB,
    - tick Enable a work volume for this environment: path `/config`, storage size `2048` MB.
4. Create the course.

This test image has no login: anyone who knows a lab's address can use it. Delete the course
after step 9 and the mail test in [Mail](operations.md#mail).

Check: as the teacher, open the course join link (see step 9). The lab starts by itself and
opens at `https://<random>.<lab domain>`: after one to two minutes for the first lab on a
worker, which pulls the image, and in about 15 seconds once the worker has it.

## 9. Launch a first lab as a student

1. Copy the course join link. Students join at `https://<web name>/shell/join/<course link>`.
2. Log in as a student account (no `teacher` role) and open the link. The first visit starts
   the lab by itself.

Check:

- The lab opens in the browser.
- On a worker, the student's work volume is under `/mnt/mydocker-fs`.
- The NFS check of [step 4](#4-block-lab-containers-from-the-nfs-server) prints `0`, then
  `124`.

After a course change, a running lab keeps its old settings: Shutdown environment, then Request
environment.

After a page reload, the course page can show Request an environment while the lab still
runs. Click it: it opens the same running lab, at the same address.

After a fresh login, the course card is collapsed and its buttons are hidden. Click the course
title to show them.

## Notes

- The pages say "reference installation" for the installation they were written from, and
  "blind test installation" for a later installation made from these pages alone, on machines
  with public addresses only.
- The reference installation used `nip.io` names, a wildcard certificate for both names, a
  mail catcher instead of an SMTP relay, and a test Keycloak. None of these is part of the
  procedure above.
- The student folder (`/student` in the course) is created owned by `root` with mode 755. An
  image that runs as a non-root user cannot write to it.
- After you create a cluster, the front shows "The compute type has been created". The cluster
  is created; the message is wrong.
- Until an administrator writes a welcome text (Admin > Content management), the browser
  console shows "Failed to load welome content" on every page. It is harmless.
- Some texts are in French only, whatever the interface language: confirmation dialogs
  ("Confirmer", "Annuler") and the login link mail.

---

Previous: [Prerequisites](prerequisites.md) | [Overview](index.md) | Next: [Configuration reference](configuration.md)
