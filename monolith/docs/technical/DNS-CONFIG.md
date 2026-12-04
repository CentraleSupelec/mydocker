# DNS names

MyDocker publishes itself under names, not bare IP addresses, because every student lab gets its
own web address. This page is the reference for what those names are and how to make them
resolve. If you are installing for the first time, follow step 2 of
[INSTALL_FOR_TEACHERS.md](INSTALL_FOR_TEACHERS.md) instead, which walks the same three choices
in order; come back here when you want the details.

## The names MyDocker builds

You choose two values in `.env`, and every name follows from them:

```bash
INSTANCE_NAME=mydocker          # a short name for this installation
BASE_DOMAIN=example.org         # the domain part, without the instance name in it
```

| name | built as | what it serves |
| --- | --- | --- |
| `mydocker-run.example.org` | `<INSTANCE_NAME>-run.<BASE_DOMAIN>` | the site teachers and students open |
| `*.mydocker-run.example.org` | anything under the run name | every student lab, and the image registry at `registry.<run name>` |
| `mydocker-cas.example.org` | `<INSTANCE_NAME>-cas.<BASE_DOMAIN>` | the CAS server, deployed in every mode |
| `mydocker-keycloak.example.org` | `<INSTANCE_NAME>-keycloak.<BASE_DOMAIN>` | the login provider, needed unless you set `AUTH_MODE=cas` |

Student lab addresses are generated, one per launch, such as
`happy-edison.mydocker-run.example.org`. This is why the wildcard matters: the names do not
exist when you install, and there is no list of them to add later.

## Option 1: no DNS account, nothing to configure

`sslip.io` and `nip.io` are free public services that resolve any name containing an IP address
to that address, with no signup and nothing to register. If your VM is `203.0.113.45`:

```bash
BASE_DOMAIN=203.0.113.45.sslip.io
INSTANCE_NAME=mydocker
```

Every name above then resolves already, wildcard included, and you still get browser-trusted
certificates. Two things to know before choosing it: the addresses contain the IP, so they are
awkward for students to bookmark and they stop working if the VM's address changes; and because
everyone shares these domains, the free certificate service applies its weekly limits across all
their users. Read the 5-per-week warning in [GETTING_STARTED](../GETTING_STARTED.md) step 3
before you install. `nip.io` and `sslip.io` are interchangeable here.

## Option 2: a domain you control

Create these records, all pointing at the VM's public IP address:

```dns
mydocker-run.example.org.        A  203.0.113.45
*.mydocker-run.example.org.      A  203.0.113.45
mydocker-cas.example.org.        A  203.0.113.45
mydocker-keycloak.example.org.   A  203.0.113.45
```

As a BIND zone fragment:

```dns
$ORIGIN example.org.
mydocker-run      IN A 203.0.113.45
*.mydocker-run    IN A 203.0.113.45
mydocker-cas      IN A 203.0.113.45
mydocker-keycloak IN A 203.0.113.45
```

**The wildcard record is not optional.** Without it the install can finish, the services can
report healthy, and every student lab is still unreachable, because the generated lab name does
not resolve. The image registry lives under the same wildcard. This is the most common cause of
an installation that looks fine and serves nothing.

The Keycloak name is not optional either, unless you have deliberately set `AUTH_MODE=cas`.
MyDocker ships with Keycloak as the login provider, so an installation without that name has
nowhere to send people to sign in.

## Option 3: no DNS at all

For a VM with no internet access, set `USE_LETSENCRYPT=false`. The installer then creates a
certificate on the VM itself, and each person who uses the platform adds entries to their own
computer's `hosts` file. Browsers will warn about the certificate every time.

A `hosts` file cannot express a wildcard, so **student labs cannot be reached in this mode**.
Choose it to look at the administration interface on an isolated machine, not to run a class.

## Checking before you install

`make preflight` is the real check: it resolves every name this installation needs, including a
nonsense name under the wildcard to prove the `*` record works, and it tells you which one is
missing rather than failing later during the install.

```bash
make preflight
```

By hand, if you want to see it yourself:

```bash
dig +short mydocker-run.example.org                  # the site
dig +short wildcard-probe.mydocker-run.example.org   # nonsense on purpose: tests the wildcard
dig +short mydocker-keycloak.example.org             # the login provider
```

All three must return the VM's address. After the install, check that the certificate is trusted
rather than working around it:

```bash
curl -sSI https://mydocker-run.example.org | head -1
```

That should answer `HTTP/2 200` with no `-k` and no warning. If you need `-k` to get an answer,
the certificate is not trusted yet, which is a certificate problem and not a DNS one: see
[REGISTRY_AND_TLS.md](REGISTRY_AND_TLS.md).

If the VM's address changes later, read
[WHEN_YOUR_ADDRESS_CHANGES.md](WHEN_YOUR_ADDRESS_CHANGES.md) before touching anything.
