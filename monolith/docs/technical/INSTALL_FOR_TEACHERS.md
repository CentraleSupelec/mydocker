# Installing MyDocker — a step-by-step guide for teachers

This guide takes you from an empty virtual machine to a working MyDocker server that you
and your students can log into, with student lab containers launching in the browser.

You do **not** need to know Ansible, Docker or Kubernetes. You will copy commands, fill in
a few values, and run one script. Every step tells you what you should see when it worked.

**Time needed:** about 20 minutes of your attention, plus 30–45 minutes of waiting while
the installer builds things.

---

## Contents

1. [What you need before you start](#1-what-you-need-before-you-start)
2. [Set up your DNS names](#2-set-up-your-dns-names)
3. [Get the installer onto your own computer](#3-get-the-installer-onto-your-own-computer)
4. [Check the disk on your VM](#4-check-the-disk-on-your-vm)
5. [Fill in your settings (`.env`)](#5-fill-in-your-settings-env)
6. [Add your users](#6-add-your-users)
7. [Run the installer](#7-run-the-installer)
8. [Make yourself administrator](#8-make-yourself-administrator)
8b. [Save a copy of your installation](#8b-save-a-copy-of-your-installation)
9. [Check that student labs work](#9-check-that-student-labs-work)
10. [Log in and use it](#10-log-in-and-use-it)
* [Command reference](#command-reference)
11. [If something goes wrong](#11-if-something-goes-wrong)
12. [Good to know / current limits](#12-good-to-know--current-limits)

---

## 1. What you need before you start

**A virtual machine** with:

| Item | Required |
|------|----------|
| Operating system | Ubuntu 22.04 |
| Memory | 8 GB |
| CPU | 4 cores |
| Disk | 80 GB |
| Access | SSH, with a user that can run `sudo` |

> **Why 8 GB matters.** With less, the server starts using swap and the first login after
> a quiet period can fail with a ticket error. 8 GB is the tested, working amount.

**Web addresses for the server.** Ideally a domain you control where you can add DNS
records — this guide writes it as `YOUR-DOMAIN.org`, so replace it with your real one
everywhere. If you do not have one, step 2 shows a free option that needs no domain and no
account at all.

**Ports 80 and 443 open** from the internet to your VM. Port 80 is not optional: the free
certificate service (Let's Encrypt) uses it to verify you own the domain. If your VM sits
behind a firewall, ask whoever manages it to allow inbound TCP 80 and 443.

**On your own laptop** (not the VM): `git`, `python3`, `ssh`, and the three small network
tools the pre-install check uses: `dig`, `nc` and `curl`. On macOS and most Linux systems
these are already installed. Check with:

```bash
git --version && python3 --version && ssh -V && dig -v && nc -h && curl -V
```

If `dig` is missing, install it (`apt install dnsutils` on Debian and Ubuntu,
`brew install bind` on macOS). Without it the pre-install check reports every one of your
DNS names as unresolvable, which looks exactly like a DNS problem you do not have.

On Ubuntu or Debian, also install `python3-venv` (`sudo apt install python3-venv`): the
installer creates its own Python environment and stops at once without it. macOS already has
what it needs. The pre-install check tests it.

If you log in to the VM with a password (`USE_SSH_KEY=false`, the default) and your
`python3` is older than 3.11, also install `sshpass` (`sudo apt install sshpass`, or
`brew install sshpass` on macOS). With that Python the installer gets an Ansible older than
2.19, which needs `sshpass` to type the SSH password; newer Ansible does it without. Check with
`sshpass -V`.

**Access to the installer repository.** Step 3 clones it. If that clone fails with a
permission or authentication error, you need to be granted access to the project first, so
ask for it before spending time on anything else.

> **Important:** you run the installer from *your laptop*. It connects to the VM over SSH
> and does everything remotely. Do not copy these files onto the VM and run them there.

---

## 2. Set up your DNS names

MyDocker needs names, not just an IP address, because each student lab gets its own web
address. You have three ways to get them — **pick one** and skip the other two.

| Option | What it is | Best for | Real certificates? |
| ------ | ---------- | -------- | ------------------ |
| A | A domain you control | A real class, long term | Yes |
| B | `sslip.io`, no signup at all | Trying it out today | Yes |
| C | No DNS, self-signed | An isolated network with no internet | No |

---

### Option B — the shortcut: no domain, no account, nothing to configure

If you just want it working today, use **sslip.io**. It is a free public service that turns
any name containing an IP address into that IP address. You register nothing.

If your VM's address is `203.0.113.45`, then in step 5 you set:

```bash
BASE_DOMAIN=203.0.113.45.sslip.io
INSTANCE_NAME=mydocker
```

and every address MyDocker needs already resolves — including the lab addresses:

```bash
dig +short mydocker-run.203.0.113.45.sslip.io                # -> 203.0.113.45
dig +short happy-edison.mydocker-run.203.0.113.45.sslip.io   # -> 203.0.113.45
```

You still get real browser-trusted certificates, because ports 80/443 reach your VM.

Two honest caveats. Your addresses are long and contain your IP, so this is for trials
rather than a course students bookmark. And because everyone shares the `sslip.io` domain,
the free certificate service applies its weekly limits across all its users. Keep your VM,
and back up before you rebuild it, as step 5 explains. (`nip.io` works identically if
`sslip.io` is ever unavailable.)

Because the IP is part of every name here, a VM that later gets a different address needs
a re-install. If your VM's address is not fixed, read
[WHEN_YOUR_ADDRESS_CHANGES.md](WHEN_YOUR_ADDRESS_CHANGES.md) before you choose this
option.

---

### Option C — no DNS at all

For a VM with no internet access. Set `USE_LETSENCRYPT=false` in step 5 and install as
usual: the installer creates the certificate on the VM itself, so there is no separate
step. Every browser will show a security warning you must click through, and **each
person** who uses it has to add lines to their computer's `hosts` file.

The certificate is built from `INSTANCE_NAME` and `BASE_DOMAIN` in your `.env`, so
whatever names you chose in step 5 are the names in it. The install prints those names
when it finishes; check that they are the names you expect. `make certs` rebuilds the
certificate later without reinstalling anything else.

One limitation to know before choosing this, because it is easy to discover the hard way:
a `hosts` file cannot express a wildcard, while every student lab gets a fresh random
subdomain, so **student labs are not reachable in this mode**. Option C is for evaluating
the administration interface on an isolated machine, not for running a class.

---

### Option A — your own domain (recommended for real use)

Use any domain you control: one your institution gives you, or one you buy (about €10/year
from any registrar). Free options that used to exist for this, like Freenom, no longer offer
free registrations. If you want a free *subdomain* instead, [DuckDNS](https://www.duckdns.org)
and [deSEC](https://desec.io) both give you one at no cost — but check that lab-style names
`(anything.mydocker-run.yourname.example)` resolve before relying on them, since not every
free provider answers deeply nested names.

Create these records, all pointing to your VM's public IP address. Pick a short name for
your installation first — this guide uses `mydocker`. It becomes the prefix of every
address.

| Type | Name | Points to | What it is |
|------|------|-----------|------------|
| A | `mydocker-run.YOUR-DOMAIN.org` | your VM IP | The website you and students use |
| A | `*.mydocker-run.YOUR-DOMAIN.org` | your VM IP | **Every student lab** — see below |
| A | `mydocker-keycloak.YOUR-DOMAIN.org` | your VM IP | The login service |
| A | `mydocker-cas.YOUR-DOMAIN.org` | your VM IP | The older login service, still installed |

> **Do not skip the `*` (wildcard) record.** Each student lab gets its own random address
> like `happy-edison.mydocker-run.YOUR-DOMAIN.org`. Without the wildcard, labs start
> successfully but nobody can open them, and the cause is not obvious. The internal image
> registry also lives under this wildcard.

**Check it worked** (wait a few minutes after adding the records):

```bash
dig +short mydocker-run.YOUR-DOMAIN.org
dig +short anything-at-all.mydocker-run.YOUR-DOMAIN.org
dig +short mydocker-keycloak.YOUR-DOMAIN.org
dig +short mydocker-cas.YOUR-DOMAIN.org
```

All three must print your VM's IP address. The middle one is the wildcard test — the name
is deliberately nonsense, and it must still answer. If it prints nothing, the wildcard
record is missing or has not spread yet.

---

## 3. Get the installer onto your own computer

```bash
git clone https://github.com/CentraleSupelec/mydocker.git
cd mydocker/monolith
make
```

`make` on its own prints the list of commands you will use in this guide. Every step below
is one of them.

---

## 4. Check the disk on your VM

Ubuntu's installer often gives the system only **half** of the disk you paid for, leaving
the rest unused. With an 80 GB disk you may only have ~40 GB available, which will run out.

Log into your VM and check:

```bash
ssh YOUR-USER@YOUR-VM-IP
df -h /
sudo vgs
```

Look at the `VFree` column from `vgs`. If it shows something other than `0`, you have
unused space. Claim it — this is safe, takes seconds, and needs no reboot:

```bash
sudo lvextend -l +100%FREE /dev/ubuntu-vg/ubuntu-lv
sudo resize2fs /dev/ubuntu-vg/ubuntu-lv
df -h /
```

`df -h /` should now show close to the full disk size. Type `exit` to return to your laptop.

---

## 5. Fill in your settings (`.env`)

Create your settings file from the provided example:

```bash
make init
```

Now open `.env` in a text editor and set the values below. Lines starting with `#` are
comments and are ignored.

```bash
# === Connection ===
VM_IP=203.0.113.45              # <-- your VM's public IP address
ANSIBLE_USER=ubuntu             # <-- the SSH username you log in with

# Choose ONE of the two options below.

# Option A — password login (simplest):
USE_SSH_KEY=false
SSH_PASS=your-ssh-password      # <-- your SSH password
BECOME_PASS=your-sudo-password  # <-- your sudo password (often the same)

# Option B — SSH key login (better if you will re-run this often):
#USE_SSH_KEY=true
#SSH_KEY_NAME=id_rsa
#SSH_PASS=
#BECOME_PASS=

# Set to true only for a brand-new VM you have never connected to before.
INSECURE_SSH=false

# === Your site ===
BASE_DOMAIN=YOUR-DOMAIN.org     # <-- your domain, WITHOUT any prefix
                                #     using option B? put 203.0.113.45.sslip.io here
INSTANCE_NAME=mydocker          # <-- the short name you chose in step 2
AUTH_MODE=oidc

# === Certificates ===
USE_LETSENCRYPT=true            # real, browser-trusted certificates
LETSENCRYPT_EMAIL=you@your-school.org   # <-- your email address (required)
LETSENCRYPT_STAGING=false       # leave false - see below

# === Components ===
ENABLE_HARBOR=false                        # leave off
ENABLE_KEYCLOAK=true                       # login provider, leave on

# === Login (Keycloak) and database ===
KEYCLOAK_ADMIN_PASSWORD=...  # already filled by make init, leave it
KEYCLOAK_DB_PASSWORD=...     # already filled by make init, leave it
POSTGRES_PASSWORD=...        # already filled by make init, leave it
```

`make init` fills the three passwords with random values. Keep them: the two database
passwords cannot change after the first install.

**About those two certificate settings:**

`LETSENCRYPT_EMAIL` is **required** and has no default. The installer stops with a clear
message if it is empty. Let's Encrypt uses it only to warn you before a certificate expires.

> **Certificates are limited to 5 per week for the same names.** Once they are used up, the
> install stops at the certificate step and you wait up to a week.
>
> - **Free:** running the installer again on the same VM, also after a failed install. It
>   keeps any certificate it already got and reuses it.
> - **Free:** a wrong address or a closed port. Before the first real certificate, the
>   installer rehearses on Let's Encrypt's test system and asks for the real one only when
>   that works.
> - **Uses one:** the first install on a VM, even if it fails later on, unless you put the
>   certificates back from a backup first (section 8b).
> - **Uses one each time:** installing on a new or rebuilt VM with the same names, deleting
>   `/var/lib/lego` on the VM, or changing `BASE_DOMAIN`.
> - **Do not change `INSTANCE_NAME`** after the first install: the install then stops at the
>   certificate step (KNOWN_ISSUES, "refusing production").
>
> Keep your VM. Before you rebuild it, take a backup and put the certificates back first
> (section 8b).

Leave `LETSENCRYPT_STAGING=false`. `true` is "practice mode": certificates no browser trusts.
The backend does not trust them either, so with the Keycloak login (`AUTH_MODE=oidc`, the
default) it never starts, and the installer refuses that combination.

**The one thing people get wrong here:** `BASE_DOMAIN` must not include your instance name.
Write `YOUR-DOMAIN.org`, not `mydocker.YOUR-DOMAIN.org`. The installer adds the prefix
itself, so including it produces broken doubled-up addresses.

> Your `.env` now contains passwords. It is already excluded from version control. Do not
> email it or commit it.

---

## 6. Add your users

Open `inventory/group_vars/all.yml` and find `keycloak_users`. That is the list of people
who can log in:

```yaml
keycloak_users:
  - username: "cassuser"
    password: "Mellon"
  - username: "casstudent"
    password: "Mellon"
  - username: "casteacher"
    password: "Mellon"
    teacher: true
  - username: "casadmin"
    password: "Mellon"
    teacher: true
```

Add one entry per person. `teacher: true` gives that person the teacher role in MyDocker,
which is what lets them create courses:

```yaml
keycloak_users:
  - username: "cassuser"
    password: "another-good-password"   # keep the account - the built-in test logs in as it
  - username: "marie"
    password: "a-good-password"
    teacher: true
  - username: "student01"
    password: "another-password"
```

The accounts are created for you inside Keycloak during the install. Nobody has to open the
Keycloak administration console.

**Change the shipped password `Mellon`.** The four accounts above ship with it, and two of them
are teachers. On a server reachable from the internet, anyone who has read this installer can
sign in with them. Give each a new password; keep `cassuser`, which the built-in test uses.
Before the first install you may delete the other three instead. After an install, change their
passwords rather than deleting them: deleting a line does not remove the account from the
server. `make preflight` warns about any account still on `Mellon`.

> These passwords are stored in plain text and are visible to anyone with access to the
> VM. That is acceptable for a trial or a classroom, **not** for a production system
> holding anything sensitive.

> There is a second list a few lines below, `cas_users`. It belongs to the older login
> service, which is still installed so that you can switch back to it by setting
> `AUTH_MODE=cas` in `.env`. Its accounts are written `name::password`, one per line; give
> them the same new passwords.

---

## 7. Run the installer

First, check everything is ready. This takes seconds and saves you a wasted 40 minutes:

```bash
make preflight
```

It verifies the tools on your laptop, your settings, that all three DNS names (including
the wildcard) point at your VM, and that ports 22, 80 and 443 can be reached. Fix anything
it flags before continuing: it ends with either `PREFLIGHT OK` or `PREFLIGHT FAILED` and a
list of what is wrong.

Before your first install, ports 80 and 443 will report `reachable, nothing serving yet`.
That is correct and expected: the thing that listens on them is installed by the very next
command. Only port 22 has to be genuinely open at this stage.

Then install:

```bash
make install
```

This takes **30–45 minutes**. It downloads the MyDocker source, compiles the application,
builds container images and starts everything. Long silences are normal, especially during
"build back-end" and "build frontend docker image".

You will see a series of blocks like this:

```
PLAY [bootstrap the host system] ***********************
TASK [...] *********************************************
ok: [mydocker-monolith]
...
PLAY RECAP *********************************************
mydocker-monolith : ok=17  changed=2  unreachable=0  failed=0
```

**How to tell it worked:** there are 7 of these `PLAY RECAP` lines, and every one says
`failed=0`. If any says `failed=1` or more, go to [section 11](#11-if-something-goes-wrong).

Near the end you should see the login service checked and found healthy:

```
"msg": "Keycloak via Caddy (cert-verified): issuer https://mydocker-keycloak.YOUR-DOMAIN.org/realms/mydocker, signing keys HTTP 200"
```

Two similar lines about CAS appear as well. That is the older login service, which is
installed alongside; the Keycloak line above is the one that describes how your students
log in.

---

## 8. Make yourself administrator

Right after installation, no one is an administrator yet. One command fixes that:

```bash
make admin USER=marie
```

Replace `marie` with your username **from your `keycloak_users` list**. The password is
read from that list. If it stops with `Keycloak refused the login`, the username or password
does not match what the server has: correct the list and run `make install` again. `PASS=` on
the command line also works (`make admin USER=marie PASS='your-password'`), but the password
then stays in your terminal's history, so prefer the list.

**How to tell it worked** — look for these two lines:

```
"msg": "admin OIDC login: LOGIN_OK: row provisioned for marie"
"msg": "backend admin SQL output: UPDATE 1"
```

`LOGIN_OK` means the command logged in as that user for you, which is what creates their
account inside MyDocker. `ROLE_ADMIN` in the roles line printed after it means that account is
now administrator; its other roles stay.

`(0 rows)` means the username is not in your `keycloak_users` list, so MyDocker could not
sign it in and no account exists to promote. The command prints the list it did find, so
check the spelling against it — waiting and retrying will not help.

Now open the site and log in. You should see administration menus.

> Earlier versions of this guide asked you to log in through the website first. That is no
> longer necessary: the command performs the login itself.

> **To make somebody else an administrator or teacher**, run the same command with their
> username. Promoting other people from inside the web interface does not currently work
> for accounts created this way — see [section 12](#12-good-to-know--current-limits).

---

## 8b. Save a copy of your installation

Once the site works, take a backup. This matters more than it sounds: it saves your
**certificates**, and replacing those is rate-limited by Let's Encrypt to five per week.

```bash
make backup
```

The archive lands in `~/mydocker-backups/` on your own computer — not on the VM, so it
survives the VM. It holds your certificates, the database (users, courses, student
enrolments), everything teachers have pushed to the built-in registry, and student files.

```bash
make backup WITH_IMAGES=1
```

adds the MyDocker program images themselves (about 8 GB, slow). Worth doing once: without
them, a rebuild has to recompile everything from source.

> The archive contains passwords and private keys. Keep it somewhere safe, and never put it
> inside the installer folder or any folder you share.

**To put a backup back**, the order matters:

```bash
make restore ARCHIVE=~/mydocker-backups/mydocker-backup-....tar.gz MODE=certs   # before installing
make install
make restore ARCHIVE=~/mydocker-backups/mydocker-backup-....tar.gz MODE=data    # after installing
```

Certificates have to be in place before the site starts, so it reuses them instead of
requesting new ones. This works only on a VM with the same names (same IP address with
`sslip.io`, same `BASE_DOMAIN` and `INSTANCE_NAME`). For other names the restore leaves the
Let's Encrypt certificate out, and the install requests a new one. The database can only go
back once the site is running. On a machine
that is already working, plain `make restore ARCHIVE=...` does everything at once.

After a `MODE=data` restore, the backend and the registry are still serving what they had
loaded before, so restart them on the VM:

```bash
docker service update --force mydocker_backend
docker service update --force mydocker_registry
```

> **Honest limitation.** The certificate half of restore (`MODE=certs`) is the part that has
> been exercised, and it is the part that protects you against the Let's Encrypt weekly
> limit. Its Let's Encrypt part (`/var/lib/lego`) is newer: tested on its own, not yet in a
> full rebuild. Putting a database back onto an installation that has already created its own
> tables is not yet proven to restore every row, so treat `MODE=data` as best-effort for
> now and check that your courses and users are actually there afterwards. Restoring onto a
> genuinely empty installation is the case it handles well.

---

## 9. Check that student labs work

This runs a complete rehearsal of what a student does: log in, start a lab container, open
it in a browser, shut it down. It cleans up after itself.

```bash
make test
```

**How to tell it worked:**

```
"msg": "M3 GREEN: launch HTTP 200, lab 1-6 1/1,
        route https://happy-edison.mydocker-run.YOUR-DOMAIN.org/ -> HTTP 200"
```

`M3 GREEN` and `failed=0` mean your installation is fully working, including the wildcard
DNS from step 2.

If this is the only step that fails, the wildcard DNS record is the first thing to suspect.

---

## 10. Log in and use it

| What | Address |
|------|---------|
| MyDocker (you and your students) | `https://mydocker-run.YOUR-DOMAIN.org` |
| Login service (you are sent there, rarely visited directly) | `https://mydocker-keycloak.YOUR-DOMAIN.org` |

Everyone starts at the MyDocker address and is sent to the login page automatically.

From the administration interface you can create a course, choose the container image
students get, and start a session. Students log in at the same address with the accounts
you listed in `keycloak_users`.

`make urls` prints these two addresses for your own installation, so you do not have to
assemble them by hand.

---

## Command reference

Every command in this guide, in one place. Run them from the `mydocker/monolith` folder on
your laptop.

| Command | What it does |
| ------- | ------------ |
| `make` | List these commands |
| `make init` | Create your `.env` from the template |
| `make preflight` | Check settings, DNS and ports before installing |
| `make install` | Install MyDocker on the VM (30-45 min) |
| `make admin USER=marie` | Make `marie` an administrator (logs them in for you) |
| `make test` | Verify a student lab launches end to end |
| `make backup` | Save certificates, database and files to `~/mydocker-backups` |
| `make restore ARCHIVE=...` | Put a backup back (`MODE=certs` before installing, `MODE=data` after) |
| `make status` | Show running services and certificate expiry |
| `make urls` | Print the addresses to open |
| `make certs` | Rebuild the self-signed certificate on the VM (option C only) |
| `make diagnose` | Collect diagnostics to share when asking for help |

### Once a month, run `make status`

Put a monthly reminder in your calendar and run:

```bash
make status
```

It prints how many days each certificate has left and whether automatic renewal is working, in
plain words. A clean report needs no action.

Certificates renew themselves, and renewal starts a full **30 days** before a certificate runs
out, retrying every day. So a monthly check gives you plenty of room: if something has gone
wrong, you will see it while the site is still working, rather than after visitors start getting
security warnings. Nothing on this installation can email you about it, which is why the monthly
look matters.

Re-running `make install` is safe: it skips work already done, so after fixing a problem
just run it again.

---

## 11. If something goes wrong

The installer is safe to re-run. It skips work that is already done, so after fixing a
problem just run `make install` again. When a problem is about settings, DNS or ports,
`make preflight` will usually name it directly.

### "Waiting for SSH" / connection refused / permission denied

Your `.env` connection details are wrong. Confirm you can connect by hand:

```bash
ssh YOUR-USER@YOUR-VM-IP
```

If that works but the installer does not, re-check `VM_IP`, `ANSIBLE_USER`, `SSH_PASS` and
`BECOME_PASS`. For a VM you have never connected to before, set `INSECURE_SSH=true`.

### The installer stops complaining about the certificate email

Set `LETSENCRYPT_EMAIL` in your `.env` to your own address (step 5). It is required and has
no default.

### Browser says the certificate is not trusted

If `LETSENCRYPT_STAGING=true` is in your `.env` (step 5), set it to `false`, run `make renew`
to get the real certificate, then run the installer again.

Otherwise, Let's Encrypt could not reach your VM.
Check that port 80 is open from the internet and that your DNS records point at the right
address.

### Certificates fail with "too many certificates"

You hit the 5-per-week limit. Nothing speeds it up: wait up to a week, then run the installer
again. Do not delete `/var/lib/lego` meanwhile. Practice mode (`LETSENCRYPT_STAGING=true`) is no
way around it: with the Keycloak login the installer refuses it. If you have a backup taken on
a VM with the same names, `make restore ARCHIVE=... MODE=certs` puts its certificate back, see
section 8b.

### `(0 rows)` when making yourself administrator

The username is not in your `keycloak_users` list, so the login could not happen and there
is no account to promote. Check the spelling against the list in
`inventory/group_vars/all.yml`. Waiting and retrying will not help, because the command in
step 8 performs the login itself.

### The installer pauses for a long time with no output at all

Look at which task it is sitting on. If it is `clone or update MyDocker repo`, this is a
known upstream annoyance: GitHub occasionally refuses an anonymous download of the source
with an authorisation error, and older versions of the installer then waited forever for a
password nobody could type. The current version detects that immediately and retries, so
you may see one line like

```text
FAILED - RETRYING: clone or update MyDocker repo (2 retries left).
```

followed by the install carrying on normally. That line is not a problem. If all three
attempts fail, re-run `make install`: it picks up where it left off.

Long silences during `build back-end` and `build frontend docker image` are different and
entirely normal. Those are compilers working.

### Labs start but the page will not open

Almost always the missing wildcard DNS record. Re-run the check from step 2:

```bash
dig +short anything-at-all.mydocker-run.YOUR-DOMAIN.org
```

It must return your VM's IP.

### The very first login of the day fails, and works when you retry

A sign the VM is short on memory. Confirm on the VM with `free -m`: if the `Swap` row shows
a large used value, give the VM more RAM. With 8 GB this should not happen.

### Nothing is reachable any more, and the VM's IP address has changed

Expected, and the fix depends on which DNS option you chose in step 2: Option A needs one
record updated, Option C needs everyone's `hosts` file updated, and Option B needs a
re-install because the address is part of every name. Full instructions, including which
`.env` settings to change:
[WHEN_YOUR_ADDRESS_CHANGES.md](WHEN_YOUR_ADDRESS_CHANGES.md).

### Something else

Collect diagnostics and share them with whoever supports your installation:

```bash
make diagnose
```

It saves one file, `artifacts/install_check.tgz` in your `mydocker/monolith` folder, and prints
its full path. Send that file privately, by email for example. Do not attach it to a public
issue: it can hold the login tickets of the sign-in test.

---

## 12. Good to know / current limits

**Promoting people from the web interface does not work for these accounts.** The user
edit form requires an email-shaped username, while login names here are plain words like
`marie`. Use the `make admin` command from step 8 for each person instead. (Fixing this needs a change
in the MyDocker application itself, not in this installer.)

**Two names always show a certificate warning, and that is normal.** The internal image
registry and the individual student labs use self-signed certificates. Only the main
address and the login service get browser-trusted ones. Students do not need to visit the
registry.

**Certificates renew themselves.** Let's Encrypt certificates last 90 days and renew
automatically about 30 days before expiry. Nothing for you to do, as long as port 80 stays
open.

**Your server survives a reboot.** Everything restarts on its own; allow about 2–3 minutes
after boot before things respond.

**Passwords in `keycloak_users` are plain text**, as noted in step 6. Fine for a trial or a
class, not for anything sensitive.

**Student lab ports are published on the VM** in the range 10100-15000, and the host
firewall does not filter them. The installer does configure a firewall: it enables UFW and
permits only SSH, 80 and 443 inbound. But Docker publishes container ports through its own
firewall rules, which are evaluated first, so the lab range stays reachable from outside
regardless of that policy. If your VM is on a public network and this matters to you,
restrict 10100-15000 one layer further out, in your cloud security group or your
institution's firewall.

**Keycloak is your login service; Harbor stays off.** Keycloak is installed and on, and
`AUTH_MODE=oidc` in `.env` is what sends your students to it. The older CAS service is
installed too, so setting `AUTH_MODE=cas` and re-running `make install` moves everyone back
to it - useful if something about the new login goes wrong for you. Harbor is an
alternative image registry that this setup does not need: leave `ENABLE_HARBOR=false`.

**Teachers can build custom lab images** from the administration interface: supply a
Dockerfile and MyDocker builds it and stores it for you. One quirk — the "wrapper script"
field is required even though it looks optional. If a build fails immediately with a server
error, that empty field is the likely reason; `#!/bin/sh` followed by `exec "$@"` is a
reasonable default.
