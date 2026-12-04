# Known issues

Things that are known to go wrong, what they look like, and what to do. Each one has been seen
on a real installation. If your symptom is not here, `make status` is the first thing to run: it
checks the stack, the certificates and the login provider, and says which part is unhappy.

## Student labs do not open, but everything else works

**Looks like:** the site loads, a student can sign in, the lab reports as started, and the lab
address does not open in the browser.

**Cause:** the wildcard DNS record is missing. Lab addresses are generated one per launch, such
as `happy-edison.mydocker-run.example.org`, so they cannot be added by hand.

**Fix:** add `*.<your run name>` as an A record pointing at the VM, then check it with
`make preflight`, which probes a deliberately nonsense name under the wildcard. See
[DNS-CONFIG.md](technical/DNS-CONFIG.md).

If you installed with no DNS at all (`USE_LETSENCRYPT=false` and entries in your `hosts` file),
this cannot be fixed: a `hosts` file has no way to express a wildcard. That mode can show you the
administration interface, not a running class.

## The dashboard says "No courses available" when the student is enrolled

**Looks like:** a student signs in successfully and the dashboard is empty, although they are
enrolled on a course.

**Cause:** the page shows the same empty message whether there are no courses or the request for
them failed. One known way to get the failure is a course created without display options, which
makes the request answer HTTP 500.

**Fix:** it is fixed in the backend. Until the release carrying the fix reaches your
installation, a course created through the administration interface with its display options
filled in does not hit it. If you can reach the database, courses stored with no display options
can be repaired:

```sql
UPDATE courses SET display_options = '{}' WHERE display_options IS NULL;
```

## The site answers 404 although every service reports healthy

**Looks like:** `docker service ls` shows everything 1/1, the install finished green, and the
front page returns 404.

**Cause:** the front end is served by a development server that stays up and keeps answering even
when its build failed, so the container looks healthy from the outside. The build itself fails
when the image is assembled with npm 6, which ignores the locked dependency list and re-resolves
everything, producing a tree that does not compile. The installer now installs npm 9 inside the
image and builds from the lock file, so a rebuild with a current checkout fixes it.

**Fix:** rebuild the front end and check the page itself rather than the service count:

```bash
./scripts/run_ansible.sh playbooks/deploy_mydocker_stack.yml
curl -o /dev/null -w '%{http_code}\n' https://mydocker-run.example.org
```

Always check that address after any front end rebuild. A green playbook run is not evidence that
the site is being served.

## A platform service disappears a few minutes after the install

**Looks like:** the install finishes, everything is up, and shortly afterwards one service is
gone from `docker service ls` and the site is broken.

**Cause:** a cleaning job in the container API used to delete any swarm service whose task had
exited successfully, with no filter for platform services.

**Fix:** it is fixed upstream. This installation builds its components from the public source, so
reinstalling, or setting a newer pinned commit, picks the fix up. If you hit it, note which
service vanished before redeploying: that tells you it was this and not a crash.

## Certificate issuance stops working for a week

**Looks like:** the certificate step fails with a rate limit message, on a host where it
previously worked.

**Cause:** the free certificate service allows five new certificates per week for the same exact
set of names. Each of these spends one: installing on a new or rebuilt VM with the same names,
deleting `/var/lib/lego` on the VM, changing `BASE_DOMAIN`. The first install
on a VM spends one even if it fails later on. Running `make install` again on the same VM, also
after a failed install, spends none: it reuses the certificate it got. On shared domains such as
`sslip.io` and `nip.io` the limits are shared with everyone else using them.

**Fix:** wait for the week to roll forward; nothing speeds it up. If you have a backup taken on
a VM with the same names, `make restore ARCHIVE=... MODE=certs` puts its certificate back, see
[Save a copy of your installation](technical/INSTALL_FOR_TEACHERS.md#8b-save-a-copy-of-your-installation).
Practice mode (`LETSENCRYPT_STAGING=true`) is no way around it with the Keycloak login: the
backend does not trust practice certificates, and the installer refuses that combination. Do
not delete `/var/lib/lego` as a troubleshooting step: it holds the account key and the current
certificate, and a deployment that keeps it renews instead of paying for a new one.

## The install stops with "refusing production"

**Looks like:** the certificate step fails with `refusing production for [...]: no completed
staging run for this exact identifier set. Run 'mydocker-cert --staging' first.`

**Cause:** one of two things. Either `INSTANCE_NAME` changed after the first install while
`BASE_DOMAIN` stayed the same, or the VM went back to an address it used months ago, whose
rehearsal has expired. The installer then skips its own rehearsal on the test system, and it
refuses to ask for a real certificate without one. Nothing has been spent yet.

**Fix:** run the rehearsal, then the install, from the installer folder:

```bash
./scripts/run_ansible.sh playbooks/certificates.yml -e letsencrypt_staging=true
make install
```

The install then uses one of the 5 weekly certificates for the new names.

## A student cannot sign in, but the administrator can

**Looks like:** the login page appears, the provider accepts the password, and the browser comes
back to the site not signed in.

**What to check first:** whether the account exists in the provider that is actually serving your
installation. MyDocker ships with Keycloak, and accounts created for the CAS mode do not exist in
it. `make urls` prints the login address for the provider your installation is using, and
[PRIMING_CAS_KEYCLOAK_BACK.md](technical/PRIMING_CAS_KEYCLOAK_BACK.md) covers creating accounts in both.

## The browser warns about the certificate

**Looks like:** every page shows a security warning that has to be clicked through.

**Cause:** either the installation is in practice mode (`LETSENCRYPT_STAGING=true`, possible only
with `AUTH_MODE=cas`), which issues certificates browsers do not trust on purpose, or it has no
internet access and is using a certificate generated on the VM.

**Fix:** if you meant to have real certificates, check `USE_LETSENCRYPT=true` and that ports 80
and 443 reach the VM from the internet, then run `make renew`, which obtains the real one.
(`make certs` does the opposite: it installs the certificate generated on the VM.) See
[REGISTRY_AND_TLS.md](technical/REGISTRY_AND_TLS.md).

## A message about missing welcome content

**Looks like:** a `Failed to load welcome content` message in the browser's developer console,
and a 404 for `/api/content/welcome`.

**Cause:** the platform has no welcome content configured.

**Impact:** none. The page renders normally. It is noise, not a fault.

## The machine's IP address changed

**Looks like:** nothing opens any more. The site, the login page and every lab address stop
answering, all at once, after the VM was rebuilt, moved, or given a new address.

**Fix:** reinstall the platform. Every part of the installation is tied to the address the names
resolved to when you installed: the names themselves if you used `sslip.io` or `nip.io`, the
certificates, and the host keys. Reinstalling is the supported answer and takes about as long as
the first install did.

Back up first if there is student work on the machine: `make backup`. If you would rather repair
it in place, and you are comfortable on the command line, the details are in
[technical/WHEN_YOUR_ADDRESS_CHANGES.md](technical/WHEN_YOUR_ADDRESS_CHANGES.md).

## An image built from an uploaded zip fails

**Looks like:** you created an image with a context zip, the page accepted it, and the build
ends in error. The build log says `failed to get fileinfo for /context/...`.

**Cause:** older versions of this installer did not keep the uploaded zip. The page reported
success, but the zip was thrown away.

**Fix:** run `make install` again to bring the installation up to date. Then, for each image
created before that update, open the image, edit it, upload its zip again, and build it.
Images created after the update keep their zip.

## Reporting something that is not here

Say which of the three DNS options you chose, whether certificates are real or practice, and
paste the output of `make status`. That is usually enough to place the problem without access to
the machine.
