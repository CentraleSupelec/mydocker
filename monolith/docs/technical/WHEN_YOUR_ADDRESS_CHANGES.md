# When your VM's address changes

This page is for one situation: the machine running MyDocker gets a different public IP
address than the one it had when you installed. That happens when the address is handed
out automatically (a campus network, a home connection), when the VM is rebuilt, or when
your IT service moves it.

How much work that costs you depends entirely on which of the three DNS options you
picked in step 2 of the install guide. Read the section for your option and skip the
others.

## Why the address matters at all

MyDocker does not hand out addresses to students, it hands out names. Each student lab
gets its own web address, the login service has its own, and the certificate that makes
the padlock appear in the browser is issued *for a name*, not for an address.

So the question is never "did my address change". It is "did my names change with it".

## Option A, your own domain: a two minute fix

Nothing in MyDocker changes. Your names stay the same, they simply need to point
somewhere new.

Update the A records you created in step 2 at your registrar, or ask your IT service to,
so they point at the new address. Wait for the change to spread (usually minutes, up to
an hour), then check:

```bash
dig +short mydocker-run.yourdomain.example
```

When that prints the new address, you are done. No re-install, no new certificates,
nothing to tell your students. Existing links and bookmarks keep working.

One loose end for later: `VM_IP` in your `.env` still holds the old address, and that is
the address the installer connects to over SSH. The running installation does not care,
but put the new one in before you next run `make preflight` or `make install`.

This is the reason Option A is recommended for a real class.

## Option B, sslip.io: you have to re-install

Under Option B your address is *inside* every name. If the VM was `203.0.113.45`, your
main address was `mydocker-run.203.0.113.45.sslip.io`. A new address means a new name for
the site, the login service, the registry and every student lab at once. There is no
record to update, because the old names describe an address that is no longer yours.

What to do:

1. Edit `.env` and put the new address in **both** places it appears. `VM_IP` is the
   address the installer connects to over SSH, and `BASE_DOMAIN` is the address built
   into your names:

   ```bash
   VM_IP=198.51.100.7
   BASE_DOMAIN=198.51.100.7.sslip.io
   ```

   Change nothing else. In particular leave `INSTANCE_NAME` alone (see the warning
   below).

2. Check the new names resolve and the ports are reachable:

   ```bash
   make preflight
   ```

3. Run the installer again:

   ```bash
   make install
   ```

   Re-running is safe. It skips the work it has already done, notices that the names have
   changed, and rewrites everything that mentions them.

4. Send your students the new address. Their old links are dead.

Your data is not affected by any of this: student work, accounts and course settings live
in the database and in volumes, which the re-install does not touch.

## Option C, self-signed with a hosts file: everyone edits their file

Your names never contained the address, so MyDocker itself needs nothing: no new
certificate, no re-install.

But every person who uses the installation wrote the old address into their computer's
`hosts` file. Each of them has to replace it with the new one. Send the new lines out and
be prepared to help the less technical people through it.

Only if you also change `INSTANCE_NAME` or `BASE_DOMAIN` do you need to run `make certs`
again and then `make install`, because that is when the *names* change.

Update `VM_IP` in your `.env` as well. Nothing breaks if you forget, but the installer
connects to that address, so `make install` would go looking for the VM in the wrong
place the next time you run it.

## What the installer fixes for you, and what it cannot

When you re-run it after a name change, the installer rewrites everything under its own
control: the front-end's addresses, the login service registration, the address the
back-end thinks the front-end has, the reverse proxy, the image registry and the
certificates.

It cannot reach outside your VM. These are yours to fix:

- links you have already handed out: emails, course pages, bookmarks;
- a link from Moodle or another learning platform, which has to be edited there;
- other people's `hosts` files, under Option C.

## Two things worth knowing before you re-install

**Keep `INSTANCE_NAME` as it is.** It is a separate setting from the address, and the
login service is registered under a filename built from it. Change the address and the
registration is rewritten cleanly; change `INSTANCE_NAME` too and an old registration is
left behind, which can make logins behave strangely. If you only moved to a new address,
only `BASE_DOMAIN` should change.

**New names mean new certificates.** Let's Encrypt limits how many certificates you may
request for the same names in a week, and the shared `sslip.io` domain counts everyone's
requests together. One move is unproblematic. Each new set of names gets its own 5 per
week, but moving back to an address you already used counts against that address's 5. If the
install then stops with "refusing production", see that entry in
[KNOWN_ISSUES](../KNOWN_ISSUES.md).
Practice mode (`LETSENCRYPT_STAGING=true`) is no way around it with the Keycloak login: the
backend does not trust practice certificates, and the installer refuses that combination.

## Could there be a name that survives an address change?

Yes in principle, and it is worth explaining because it is the obvious question after
reading the Option B section.

The idea is to register a free name from a dynamic DNS provider (deSEC and DuckDNS are
the two credible free ones) and have the VM tell the provider its new address whenever it
changes. The name stays the same forever, so certificates, your `.env`, your students'
links and everything else stay valid, and an address change becomes invisible, as in
Option A but without owning a domain.

**This is not available today.** It is not simply a matter of typing the name into
`.env`, for one specific reason: student labs live at deeply nested names, of the shape
`somename.mydocker-run.yourname.example`. Some free providers answer only the exact
hostname they gave you and nothing below it, and on such a provider the administration
interface would work while no lab would open. Before this becomes an option in this
guide, that has to be proven for the specific provider, and the installer needs a small
service that keeps the address up to date.

Until then: if your address is stable, use Option A or B. If it changes often and you can
get a domain name, Option A costs about ten euros a year and removes the whole problem.
