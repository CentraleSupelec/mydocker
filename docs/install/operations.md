# Operations

Run the Ansible commands from the inventory directory.

## Back up and restore the database

All MyDocker state except student work is in the PostgreSQL database `thuv` on the web node.
Student work is on the NFS export; see
[Recovery obligations](architecture.md#recovery-obligations-for-storage).

Back up, on the web node:

```sh
sudo install -d -o postgres -m 700 /var/backups/mydocker
sudo -u postgres pg_dump -Fc -f /var/backups/mydocker/thuv-$(date +%F).dump thuv
```

Copy the dump off the web node. A daily cron entry for `root` that keeps 14 days:

```text
30 2 * * * su postgres -c "pg_dump -Fc -f /var/backups/mydocker/thuv-$(date +\%F).dump thuv" && find /var/backups/mydocker -name 'thuv-*.dump' -mtime +14 -delete
```

Restore, on the web node. This replaces the whole database:

```sh
sudo systemctl stop thuv
sudo -u postgres dropdb thuv
sudo -u postgres createdb -O thuv thuv
sudo -u postgres pg_restore --no-owner --role=thuv -d thuv /var/backups/mydocker/<file>.dump
sudo systemctl start thuv
```

Check: `systemctl is-active thuv` is `active`, the back log shows no stack trace, and you can
log in.

Keep the inventory and `.vault-pass` with the backups: rebuilding a lost web node needs them,
then the restore above.

The backup, its command as root, and the restore were run on the reference installation. The
cron schedule itself was not.

## Upgrade to a new release

1. Back up the database (above). The back migrates the database schema when it starts; the
   dump is your way back.
2. Set the new `back_version`, `front_version` and `docker_api_version` in
   `group_vars/all/variables.yml`.
3. Run the web play:

    ```sh
    ansible-playbook -i hosts --vault-password-file .vault-pass centralesupelec.mydocker.web
    ```

    On a web node that is already installed, this play prints one red error and goes on:
    `Timeout when waiting for 127.0.0.1:443 to stop`, then `...ignoring`. nginx already
    listens on 443, so the play skips its first-install nginx and certificate steps. The same
    error appears on every later run of the web play. The checks of step 4 confirm nginx.

    Every run of the web play restarts the Docker API (`thuv-docker`) on the manager. On the
    blind test installation, running labs kept running through it.

4. Run the checks of [step 5](installation.md#5-install-the-web-node-and-the-docker-api).

Run on the reference installation between two releases with no database change between them,
with two labs running: the play took a minute, the labs kept running, and the API answered
again within two minutes after the play. An upgrade that migrates the database was not run.

To change the volume plugin tag, set the new `docker_swarm_volume_plugin`, then:

```sh
ansible-playbook -i hosts --vault-password-file .vault-pass centralesupelec.mydocker.swarm \
  -e docker_swarm_volume_upgrade=true
```

The plugin is disabled during the upgrade: run it when no lab is running. The plugin upgrade
was not run on the reference installation.

## Renew the lab certificate

The lab reverse proxy reads the certificate files when it starts. A file replaced on the node
is not seen by the running proxy.

1. Copy the new files to every swarm node:

    ```sh
    ansible-playbook -i hosts --vault-password-file .vault-pass place-lab-cert.yml \
      -e lab_cert=/path/to/fullchain.pem -e lab_key=/path/to/privkey.pem
    ```

2. On the manager, run this command. It restarts the proxy on every node, one node at a time;
   each proxy stops for a few seconds:

    ```sh
    sudo docker service update --force caddy_server
    ```

Check, on each swarm node, with the address of a running lab:

```sh
echo | openssl s_client -connect 127.0.0.1:443 -servername <lab address> 2>/dev/null \
  | openssl x509 -noout -enddate                     # the new expiry date
```

## Add and remove a worker

Add. The `shared-pool` label comes last: as soon as a worker carries it, new labs can start
there, and they must not start before the NFS isolation rule is in place.

1. Allow the new machine on the NFS export.
2. Put it in `hosts` under `[docker_swarm_worker]`, with `caddy_server=true` and without
   `labels`.
3. Run, in this order:

    ```sh
    ansible-playbook -i hosts --vault-password-file .vault-pass place-lab-cert.yml \
      -e lab_cert=/path/to/fullchain.pem -e lab_key=/path/to/privkey.pem
    ansible-playbook -i hosts --vault-password-file .vault-pass centralesupelec.mydocker.swarm
    ansible-playbook -i hosts --vault-password-file .vault-pass nfs-isolation.yml
    ```

    If you use `edge-firewall.yml`, run it first, on the whole inventory, before these three
    commands: until the manager's rules include the new worker, the manager refuses its join.
    This order was not tried.

4. Run the checks of [step 3](installation.md#3-install-docker-the-swarm-and-the-volume-plugin)
   and the host checks of [step 4](installation.md#4-block-lab-containers-from-the-nfs-server)
   on the new worker.
5. Add `labels='["shared-pool"]'` to the new worker in `hosts` and run the swarm play again,
   on the whole inventory: do not use `--limit`, because a worker join needs the manager in
   the run. The play is meant to add the label and change nothing else.

Run on the reference installation by removing a worker and adding it back: in that run, the last
swarm play changed only the label, and a lab then started on the worker with its files and
without access to the NFS server.

Remove. The labs on the worker restart on the other workers: students lose their session, not
the files on their MyDocker volumes. On the reference installation a moved lab answered again
within a minute. For a course with a TCP port (SSH, for example), the address students see is
the address of the worker their lab started on, and it is not updated when the lab moves: after
step 3, those students must stop their environment and request it again (from the design, not
tried).

1. If the lab DNS record points at this worker, take the worker out of the record and wait for
   the record's lifetime (TTL) to pass.
2. On the manager, note the labs on the worker, then move them away:

    ```sh
    sudo docker node ps <worker> --filter desired-state=running --format '{{ .Name }}' \
      | cut -d. -f1 | grep -v '^caddy_'
    sudo docker node update --availability drain <worker>
    ```

    The first command prints the lab names. `caddy_server` is left out: it is the lab proxy,
    which stops on a drained worker. Go on only when each lab runs on another worker, and its
    address answers:

    ```sh
    sudo docker service ps <lab> --filter desired-state=running --format '{{ .Node }} {{ .CurrentState }}'
    sudo docker service inspect <lab> --format '{{ index .Spec.Labels "caddy_0" }}'   # its address
    ```

3. On the worker: `sudo docker swarm leave`.
4. On the manager: `sudo docker node rm <worker>`.
5. Remove the worker from `hosts`. If you use `edge-firewall.yml`, run it again, so the other
   nodes stop accepting swarm traffic from the removed machine.
6. Until the next two steps are done, the machine still mounts the export and can read every
   student's files. Power off or wipe it. If it stays in use, on the machine: stop Docker,
   unmount the export, check that no NFS mount is left, then delete the `/mnt/mydocker-fs`
   line from `/etc/fstab` and the lab certificate and key (`caddy_cert_file_source_path`,
   `caddy_key_file_source_path`). Docker can be started again after this.

    ```sh
    sudo systemctl stop docker.socket docker
    sudo umount /mnt/mydocker-fs
    findmnt -t nfs,nfs4                 # prints nothing
    ```

    If `findmnt` lists a mount, unmount its target with `sudo umount`, or reboot the machine.

7. On the NFS server, remove the worker's address from the export and apply the change
   (`sudo exportfs -ra` for a Linux server).
8. If the machine still runs, a mount attempt from it must fail with `access denied by server`:

    ```sh
    sudo mkdir -p /root/nfs-check
    sudo mount -t nfs -o ro,soft <nfs-ip>:<export path> /root/nfs-check
    ```

    If the mount succeeds, run `sudo umount /root/nfs-check` and fix step 7.

## Restarting Docker on a swarm node

`sudo systemctl restart docker` stops every lab on that node. The volume plugin restarts with
Docker, and each plugin start leaves extra mounts behind on current runc versions. After
several restarts on one node, reboot it instead.

## What to watch

| What | Where | Healthy |
|---|---|---|
| Back | Web node, `systemctl is-active thuv` and `systemctl is-enabled thuv` | `active`, `enabled` |
| nginx | Web node, `systemctl is-active nginx` | `active` |
| Docker API | Manager, `systemctl is-active thuv-docker` | `active` |
| Swarm | Manager, `sudo docker node ls` | All nodes `Ready` |
| NFS | Each swarm node, `findmnt /mnt/mydocker-fs` | The export is mounted |
| NFS free space | One swarm node, `df -h /mnt/mydocker-fs` | Room for the rest of the term |
| NFS isolation | Each swarm node, `sudo iptables -C DOCKER-USER -d <nfs-ip> -j DROP` | Exit code 0 (the rule is in place) |
| Database backup | Off the web node | A recent dump |
| Web certificate | Web node | Renewed automatically; see [Web certificate renewal](#web-certificate-renewal) |
| Lab certificate | Swarm nodes | Renewed by you, before it expires |
| Host firewall, if you use `edge-firewall.yml` | Each swarm node, `systemctl is-active mydocker-edge-firewall` | `active` |
| gRPC certificates | `grpc-tls.yml` | Expire 825 days after generation |

## Web certificate renewal

Two jobs renew the web certificate on the web node: certbot's own timer, twice a day, and a
monthly `root` cron job that the installation adds, `letsencrypt renew && service nginx restart`.
The timer renews first but does not reload nginx, so nginx keeps the old certificate until the
monthly job restarts it, up to a month later. The old certificate can expire in that time.

After the installation, add a hook on the web node, so nginx loads each new certificate at once:

```sh
printf '#!/bin/sh\nsystemctl reload nginx\n' | sudo tee /etc/letsencrypt/renewal-hooks/deploy/reload-nginx
sudo chmod 755 /etc/letsencrypt/renewal-hooks/deploy/reload-nginx
```

Check:

```sh
sudo /etc/letsencrypt/renewal-hooks/deploy/reload-nginx && systemctl is-active nginx   # active
```

After a renewal, nginx serves the new certificate. These two commands print the same
`notAfter=` line:

```sh
sudo openssl x509 -noout -enddate -in /etc/letsencrypt/live/<web name>/cert.pem
echo | openssl s_client -connect 127.0.0.1:443 -servername <web name> 2>/dev/null \
  | openssl x509 -noout -enddate
```

The hook was not tried on the reference installation.

## Student data

MyDocker never deletes student volumes. They stay on the export when a lab stops, and when a
course is deleted: deleting a course only marks it deleted, and an administrator can restore
it. On the blind test installation (see [Notes](installation.md#notes)), the volumes of a
deleted course were still on the export.

On the export, a student's data is in these volumes, depending on the course settings:

- `<user id>-<course id>`: the work volume of one course,
- `student-<user id>`: the personal volume, shared across courses.

To delete them, for example at the end of a term:

1. Find the user's id, on the web node:
   `sudo -u postgres psql thuv -c "SELECT id, username FROM users;"`.
2. On the manager, check that none of the student's labs runs. This prints nothing:

    ```sh
    sudo docker service ls --format '{{ .Name }}' | grep -E '^<user id>-' | grep -v -- '-admin$'
    ```

3. On any swarm node, list the volumes and remove the student's:

    ```sh
    sudo docker volume ls
    sudo docker volume rm <volume>
    ```

`docker volume ls` also lists `.mydocker-nfs-ready`. Never remove it: it is the ready marker,
and without it no lab starts.
`docker volume rm` deletes the folder and every file in it on the export. Only your NFS backup
can bring it back. This removal was not run on the reference installation; it follows from the
code of the volume plugin and of the Docker API.

## Mail

The back sends two kinds of mail only:

- deployment error mails, from worker autoscaling (not used by this installation),
- the login link for external access to a course, at `POST /api/auth/magic-link`, when a
  course has external access on.

To test the relay, use the test course of installation step 8 before you delete it, or a
throwaway course created the same way. External access lets anyone with the link and any e-mail
address in until its expiry date, so do not test on a real course.

1. Admin > Courses, edit the test course and tick Activate external access. A required field,
   Expiration date of the external access, appears above the session dates. Fill it and save
   the course.
2. The course edit page now shows a link, `https://<web name>/course/<course uuid>/magic-link`.
   Open it, enter an e-mail address, and click Send login link.
3. On the web node, `sudo journalctl -u thuv | grep 'Magic link email sent'` shows
   `Magic link email sent to <address>`, and the mail arrives. If it fails,
   `grep 'Failed to send magic link email'` on the same log shows the relay's error.

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| Lab stays pending, "no suitable node" | No worker carries `shared-pool` | Add `labels='["shared-pool"]'` to the workers, run the swarm play |
| Lab restarts in a loop, exit code 127 | The course Command expects an image built for MyDocker | Clear the Command field of the course |
| Back log: "Unable to resolve host" | Cluster Go address is a host name the web node cannot resolve | Use the manager address, then restart `thuv` |
| Swarm play stops: "/etc/mydocker/labs.crt and /etc/mydocker/labs.key on <node> are not a usable pair (...)" | On that node the lab key does not match the certificate, is encrypted, or cannot be read | Run `place-lab-cert.yml` with the matching certificate and an unencrypted key, then the swarm play. If `caddy_server` already runs, also run `sudo docker service update --force caddy_server` on the manager |
| Swarm play stops: "No reverse proxy host of the swarm managed by <manager> has the certificate and key" | The lab certificate or key is missing on every node with `caddy_server`, or `caddy_cert_file_source_path` or `caddy_key_file_source_path` names another path | Check the two paths in `group_vars/docker_swarm/variables.yml`, run `place-lab-cert.yml`, then run the swarm play |
| Web play fails on the trust probe of the lab domain with "internal_error" | Collection older than 0.39.1: no certificate is served before the first lab exists | Upgrade the collection, run the swarm play, then the web play |
| Web play fails on the trust probe of the lab domain: "untrusted: ... PKIX path building failed" or "No subject alternative DNS name" | The lab certificate does not chain to a public CA, or does not cover the lab domain | Use a publicly trusted wildcard for the lab domain, run `place-lab-cert.yml`, then on the manager `sudo docker service update --force caddy_server` |
| Web play warns "JVM trust not checked: unreachable: ..." | The web node cannot reach the reverse proxy: `mydocker-trust-probe.<lab domain>` does not resolve from the web node, port 443 is blocked between the web node and the swarm, or the proxy does not answer | On the web node, `getent hosts mydocker-trust-probe.<lab domain>` must print a swarm node address (see [Prerequisites](prerequisites.md#tls-certificates)). Then, on the manager, `sudo docker service ps caddy_server`. If a task is not running on a node, check that the lab certificate and key are on that node and print the same key: `sudo openssl x509 -noout -pubkey -in /etc/mydocker/labs.crt` and `sudo openssl pkey -pubout -in /etc/mydocker/labs.key`. Run `place-lab-cert.yml`, then the swarm play, then on the manager `sudo docker service update --force caddy_server`, then the web play |
| Back stops at start: "Cannot pass null or empty values to constructor" | Collection older than 0.39.0 | Upgrade the collection, run the web play |
| Back down after a web node reboot, `systemctl is-enabled thuv` is `disabled` | Collection older than 0.39.0 | `sudo systemctl enable --now thuv`, upgrade the collection |
| Play fails: "Failed to find handler" on a `.zip` | Collection older than 0.39.0, `unzip` missing | Upgrade the collection |
| Volume errors: "backing store not ready" | NFS export not mounted | `sudo mount /mnt/mydocker-fs`, then `sudo systemctl restart docker` |
| Docker inactive on a swarm node after boot, journal: "Dependency failed for Docker Application Container Engine" | `mydocker-nfs-isolation` or `mydocker-edge-firewall` could not add its rules, so Docker refused to start | `systemctl --failed` names the unit. `sudo journalctl -u <unit>`, fix the cause, then `sudo systemctl start docker` |
| Web play fails on `Pull rsync image`: "Permission denied" | Collection older than 0.39.1: Ansible reused an SSH connection opened before the swarm play added `ansible_user` to the `docker` group | Upgrade the collection and run the web play again. Or, on the control machine, `rm -f ~/.ansible/cp/*`, then run the web play again |
| Site down after a green web play | nginx stayed stopped after an earlier failed run | `sudo systemctl restart nginx` |
| Course change not applied | The lab still runs with the old settings | Shutdown environment, then Request environment |

---

Previous: [Example inventory](examples.md) | [Overview](index.md) | Next: [Security](security.md)
