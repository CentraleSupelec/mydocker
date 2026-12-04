# Getting started

The shortest path from nothing to a working MyDocker. It uses free web addresses that need no
domain and no account, and free real certificates, so you can get it running today and decide
about a real domain afterwards.

Allow about an hour, most of it waiting.

## 1. What you need

A virtual machine running **Ubuntu 22.04**, with **8 GB memory, 4 CPUs, 80 GB disk**, an SSH
login that can use `sudo`, and **ports 22, 80 and 443 reachable from the internet**. Less than
8 GB causes login failures that look like something else.

On your own computer, not the VM: `git`, `python3`, `ssh`, `dig`, `nc`, `curl`. Check with:

```bash
git --version && python3 --version && ssh -V && dig -v && curl -V
```

If `dig` is missing, install it (`apt install dnsutils`, or `brew install bind` on macOS).
Without it, the check in step 5 reports every address as unreachable.

On Ubuntu or Debian, also install `python3-venv` (`sudo apt install python3-venv`). macOS
already has what it needs. `make preflight` in step 5 checks it.

If you log in to the VM with a password (`USE_SSH_KEY=false`, the default in step 3) and
`python3 --version` above shows a version older than 3.11, also install `sshpass`:
`sudo apt install sshpass`, or `brew install sshpass` on macOS. Check with `sshpass -V`.

You run everything from your own computer. It connects to the VM over SSH by itself.

## 2. Get the installer

```bash
git clone https://github.com/CentraleSupelec/mydocker.git
cd mydocker/monolith
```

## 3. Fill in your settings

```bash
make init
```

That creates `.env`. Open it and set these, leaving everything else as it is. Replace
`203.0.113.45` with your VM's IP address, in both places:

```bash
VM_IP=203.0.113.45
ANSIBLE_USER=ubuntu
USE_SSH_KEY=false
SSH_PASS=your-ssh-password
BECOME_PASS=your-sudo-password

BASE_DOMAIN=203.0.113.45.sslip.io
INSTANCE_NAME=mydocker

USE_LETSENCRYPT=true
LETSENCRYPT_EMAIL=you@your-school.org
```

`make init` already filled `KEYCLOAK_ADMIN_PASSWORD`, `KEYCLOAK_DB_PASSWORD` and
`POSTGRES_PASSWORD` with random values. Leave them as they are. The Keycloak admin password is
the one you use to sign in to the Keycloak console.

`sslip.io` is a free public service that turns any address containing an IP into that IP, so
every address MyDocker needs already works, with nothing to register.

> **Read this before you install: certificates are limited to 5 per week.**
>
> The certificate service (Let's Encrypt) gives at most **5 certificates per week for the same
> addresses**. Once they are used up, the install stops at the certificate step, and you wait
> up to a week. Nothing you can do speeds that up.
>
> - **Free:** running `make install` again on the same VM, also after a failed install. It keeps
>   any certificate it already got and reuses it.
> - **Free:** a wrong address or a closed port. Before the first real certificate, the installer
>   rehearses on the certificate service's test system, and asks for the real one only when
>   that works.
> - **Uses one:** the first install on a VM, even if it fails later on, unless you put the
>   certificates back from a backup first (step 7).
> - **Uses one each time:** installing on a new or rebuilt VM with the same IP address,
>   deleting `/var/lib/lego` on the VM, or changing `BASE_DOMAIN`.
> - **Do not change `INSTANCE_NAME`** after the first install: the install then stops at the
>   certificate step (see KNOWN_ISSUES, "refusing production").
>
> So keep your VM. If you have to rebuild it, run `make backup` first and put the certificates
> back before installing again, see step 7. Do not set `LETSENCRYPT_STAGING=true`: with the
> Keycloak login, the installer refuses it.

Your `.env` now holds passwords. It is already excluded from version control.

## 4. Add the people who will log in

Open `inventory/group_vars/all.yml`, find `keycloak_users`, and add one entry per person.
`teacher: true` is what lets someone create courses:

```yaml
keycloak_users:
  - username: "cassuser"
    password: "another-good-password"   # keep the account, the built-in test uses it
  - username: "marie"
    password: "a-good-password"
    teacher: true
  - username: "student01"
    password: "another-password"
```

The list already holds four accounts with the password `Mellon`: `cassuser` (the built-in test
uses it), `casstudent`, and two teachers, `casteacher` and `casadmin`. On a server reachable from
the internet, anyone can sign in with them, so give each one a new password, here and in
`cas_users` just above (one line per account, written `name::password`). Before the first install
you may delete `casstudent`, `casteacher` and `casadmin` instead. After an install, change their
passwords rather than deleting them: deleting a line does not remove the account from the
server. `make preflight` warns about any account still on `Mellon`.

The accounts are created during the install. Nobody has to open any administration console.

These passwords are stored in plain text on the VM. Fine for a trial or a class, not for
anything sensitive.

## 5. Check, then install

```bash
make preflight
```

Seconds, and it saves you a wasted 40 minutes. It ends in `PREFLIGHT OK` or tells you exactly
what is wrong. Before the first install, ports 80 and 443 reporting `reachable, nothing serving
yet` is correct.

```bash
make install
```

30 to 45 minutes. Long silences are normal while it compiles the application and builds images.
It worked if every `PLAY RECAP` line says `failed=0`.

## 6. Make yourself administrator, then try it

```bash
make admin USER=marie
```

Use your own username from step 4. The password is read from that list. Look for `LOGIN_OK`,
then `ROLE_ADMIN` in the roles line the SQL prints. If it stops with `Keycloak refused the
login`, check the username and password in step 4, then run `make install` again before
`make admin`: the list is applied to the server only during the install.

```bash
make urls      # the addresses to open
make test      # starts a real lab and opens it, then cleans up
```

`make test` ending in `M3 GREEN` means the installation works end to end, labs included.

Open the site and sign in. The administration panel is behind the shield icon at the top
right. To create a course and let students in: [Your first course](FIRST_COURSE.md).

## 7. Once it works

**Take a backup**: `make backup`. It saves your certificates, database and files to
`~/mydocker-backups` on your own computer. The certificates are the part you cannot replace
quickly (5 per week, see step 3).

**If you rebuild the VM with the same IP address**, put the certificates back before installing,
so no new one is requested:

```bash
make restore ARCHIVE=~/mydocker-backups/mydocker-backup-<date>.tar.gz MODE=certs
make install
make restore ARCHIVE=~/mydocker-backups/mydocker-backup-<date>.tar.gz MODE=data
```

On a VM with a new IP address, the addresses change, so the restore leaves the old Let's
Encrypt certificate out and the install requests a new one. Details, and one restart after the data restore:
[Save a copy of your installation](technical/INSTALL_FOR_TEACHERS.md#8b-save-a-copy-of-your-installation).

**If something looks wrong**, [KNOWN_ISSUES.md](KNOWN_ISSUES.md) lists what goes wrong, what it
looks like, and what to do.

**To use your own domain instead of `sslip.io`**, or to install without internet access, the
full guide covers every option:
[technical/INSTALL_FOR_TEACHERS.md](technical/INSTALL_FOR_TEACHERS.md).
