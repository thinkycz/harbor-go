# Harbor Dev and live testing

Use the development build for isolated work. Never point automated tests at the live profile. The live app can stay open. See [current workflows](harbor-workflows.md) for operational health. Backups remain deferred.

## Unattended Laravel lifecycle

Run `bash scripts/acceptance.sh lifecycle` on an Apple Silicon Mac with Lima, Go, Git, Python 3 and the local MySQL restore tools. The command creates a new mountless Ubuntu 24.04 guest, a temporary Harbor database and a synthetic Git origin. Package downloads require network access. The guest hosts its own DNS entries and Pebble certificate authority. No public DNS, repository or cloud account is required.

The MCP test starts with a registered root connection and a synthetic trust grant. Its private test peer provides the generated credential and accepts the verified account handoff. Any user dialog fails the test. It exercises bootstrap, package refresh, base installation, reboot when required, software installation, autodeploy, read-only key registration, HTTPS, monitoring, queued mail, cron, encrypted backup, restore verification and website retirement. The test checks the live site after a further reboot.

The paired-site test exercises Harbor’s remote provisioning and release programs directly. It checks an additive migration, a failed release, rollback, Redis expiry, Scout indexing, cross-site isolation, interrupted retirement and stale reviews. Both paths compare inventory before VM teardown. The comparison covers site resources, including accounts, databases, FPM pools, nginx sites and service definitions. Shared software and audit history are outside that comparison.

Normal retirement keeps recovery data. Only the disposable lab runs `scripts/purge-fixture.py` against its own retired development sites. The harness destroys the temporary profile and guest on exit, including the local recovery keys and the guest-only Git and ACME infrastructure.

## Local build

For personal production updates, see [Keep Keychain access across personal Mac updates](harbor-workflows.md#keep-keychain-access-across-personal-mac-updates). Run `bash scripts/test-local-signing.sh` to verify migration and access across three different builds in a temporary keychain.

Run `npm ci` once if dependencies are missing. Run `npm run package` for the packaged web edition in `dist/harbor-dev`. Start that executable with `serve` and open `http://127.0.0.1:8010`. Run `bash scripts/desktop.sh --dmg` for the Apple Silicon Mac app and ad hoc signed disk image. The app needs macOS 14 or later and the build needs Swift and Apple command line tools. Quit the web edition before starting the Mac app against the same directory.

The default development profile is a private Harbor Dev directory under Application Support. An empty profile has no servers. The application rejects the production directory, non-lab databases, unknown SSH targets and custom keys. The SSH connection pins the registered Lima host key, uses loopback, disables the agent and ignores ordinary OpenSSH configuration. Public checks require explicit .test port mappings. Guest machines can still access package repositories. Use only synthetic projects and data.

The native launcher uses a temporary WKWebView data store, a random loopback port and an HTTP-only cookie derived from a per-launch credential supplied over a private pipe. The child stops when the pipe closes. The menu bar is optional. Only validated ticket IDs can request an external Terminal launch. The operator reviews the change in Terminal. Never enter sudo passwords into the web UI.

## Unlock sudo on the Mac

For automatic access, choose **Trust this server** on a disposable server. Verify a second server remains untrusted. Run operations before and after idle expiry, lock and unlock the Mac, and reopen Harbor. Check that Activity records automatic authorization and **Access → Revoke trust** restores manual review. Trusted servers use independent sessions. Test Keychain failure with an isolated test store.

For manual access, leave the server untrusted.

1. Open a registered lab server in Harbor Dev. Choose **Unlock sudo** in the breadcrumb row. Confirm the displayed SSH account and alias in the native Mac dialog. Use only a disposable guest password in this build.
2. Enter the password once. Leave **Remember in Keychain on this Mac** off for a session only. If enabled, Harbor saves the password after a matching successful unlock receipt. On future unlocks choose **Use Keychain** and authenticate with your Mac. To change it choose **Enter manually** and select **Replace password in Keychain**. To delete it lock first, reopen the dialog and choose **Forget password**. Orphaned entries after a server rename or replacement can be removed in Keychain Access under Harbor Dev · sudo.
3. Unlock administrator access in the native app. Refresh private inventory, review a service operation and verify the result. Test expiry and lock. A locked scan retains previous verified results and their timestamps. Unlock and scan again to refresh them. Unlock verifies the same privileged Python helper used for reviewed tasks. The Management helper card follows the current session independently of the last unattended probe. Background access off is expected on password-protected accounts and requires no sudoers change. An explicit denial or a timed-out probe still needs review.
4. Press **⌘L** to lock. One manual session can be unlocked at a time. Closing the window, locking the Mac, sleeping, quitting or saving that connection ends the session. Harbor times out after 15 idle minutes. The remote sudo policy may expire sooner. No background command refreshes the timestamp. If interrupted during a change, verify Activity and the remote state before preparing another ticket.

The native secure field sends the credential over the child process pipe. The status route accepts reads only. The authenticated SSH connection sends the password to sudo over standard input. The password is excluded from web forms, CLI arguments, tickets, SQLite and activity logs. Preferences hold presence flags and a list of scope identifiers. Harbor checks Keychain trust records independently. Manual unlock requests Mac authentication. Trusted access uses noninteractive Keychain reads. The account reference is scoped to the profile, server connection and pinned lab host key. A change to the SSH trust record needs a fresh review.

The desktop session supports embedded administrator tasks and privileged resource operations. It requires a server that allows non-TTY sudo validation and timestamp reuse by the same parent process. Harbor does not edit sudoers. If that policy is unavailable use the standalone Terminal workflow. Do not enable passwordless administration just to make this feature work.

## Three-machine test

Use an isolated Lima installation with the Ubuntu template available. Run from the repository root in one shell.

```sh
export LAB="$(mktemp -d /tmp/harbor-lab.XXXXXX)"
export LIMA_HOME="$LAB/vms" HARBOR_DATA_DIR="$LAB/profile" HARBOR_MODE=lab
bash scripts/check-lab.sh
"dist/Harbor Dev.app/Contents/MacOS/HarborDev" --smoke-test
```

The check creates primary, secondary and recovery guests without host mounts or automatic port forwarding. It provisions the test tools and an nginx static fixture in the primary VM, opens one temporary loopback tunnel on port 18081, runs the Go suite including real SSH and removes the tunnel. It intentionally commits a missing index in the disposable Git repository and reverts it after verifying recovery. The in-memory feature database is separate from the desktop profile.

For interactive use, run the app executable without the smoke flag from the same shell. Add each alias under Servers using `harbor-lab-primary`, `harbor-lab-secondary` or `harbor-lab-recovery`. Leave SSH user and port empty. To check the fixture from Harbor, keep this forward open in a shell with the same lab variables.

```sh
ssh -F "$LIMA_HOME/harbor-lab-primary/ssh.config" -o ControlPath=none -o ControlMaster=no -o ExitOnForwardFailure=yes -N -L 127.0.0.1:18081:127.0.0.1:80 lima-harbor-lab-primary
```

Stop the forward with Ctrl+C. Stop guests with `limactl stop harbor-lab-primary harbor-lab-secondary harbor-lab-recovery` under the same LIMA_HOME. After restarting guests run `python3 scripts/lab.py` again to register their current ports. Keep the lab identity and all SQLite files outside Git.

## Operator workflows

- Press ⌘K to find a server, then search within its projects. Stars pin destinations. The header theme button cycles between system, light and dark.
- Use Deployments to compare and load saved versions. The latest twenty are shown. Drafts are plaintext in private local SQLite. Keep secrets out of commands. Pattern checks cannot establish that arbitrary project build scripts are safe.
- Resolve the revision after changing settings. The review expires after ten minutes. Deployment rechecks the expected branch before cloning. Rollback rechecks the displayed previous release and project version. It cannot undo schema changes. The retained release list is read-only. Plan disk capacity because successful deployments no longer prune old releases.
- Use the in-app review dialog for supported operations. If interrupted, inspect the remote state and Activity before retrying. Test legacy Terminal recovery separately.
- Monitoring charts combine available five-minute readings up to 30 days. Missing periods remain gaps. These charts alone cannot prove uninterrupted operation.

## Offline evidence

Build the standalone collector with `python3 scripts/evidence.py`. The resulting `dist/harbor-evidence.pyz` contains the scope calculation, read-only collector and shared rotation checks. It does not launch the Go service. Use it only in a reviewed evidence session with the independently recorded monitoring scope digest. Keep that digest and reports private. Never derive an expected value by blindly accepting the current server state.

Run `python3 -IB harbor-evidence.pyz REVIEWED_SCOPE_SHA256` under authorized read access on the monitored host. Capture stdout privately with mode 0600 outside this repository. A failed command or an incomplete capture cannot establish readiness. Retry if the monitor advanced during the read. Collect after at least 168 healthy hours and while samples remain available. Samples expire after 30 days. Preserve the first qualifying report while waiting for automatic renewals.

The collector checks retained sample timestamps and route outcomes, incidents, monitored scope and evidence for each configured certificate lineage and all its hostnames. A pending rotation leaves the decision at NO-GO. A complete collector result still requires operator review. Only genuine timer events with matching previous and replacement fingerprints across aliases, valid dates, reload and serving evidence qualify. Never use forced renewals to shorten the wait.

Compare fresh inventory with the saved observation interval. Import the private JSON in Operational health. Review an independent one-hour offline interval separately. The local record stores the scoped sample digest. An operator-provided report is not a cryptographically signed attestation. Preserve original evidence independently. A changed interval or monitored resource set needs new evidence. Refresh stale checks and review provider recovery and credential ownership. Download the private handover report. Its checksum covers all bytes before the final checksum line.

A GO decision authorizes no action. Approve cleanup, disconnection, credential revocation and subscription cancellation independently. No automated retirement is included.

### Additional disposable rehearsals

For the additional database rehearsal install mysql-server and postgresql on the disposable secondary guest, then set `HARBOR_CATALOG_TEST=1` for the password fixture. It checks locked, unlocked and relocked inventory, including timestamps and the packaged scan timeline.

After packaging the Mac app and running the three-machine test, run `bash scripts/password-fixture.sh` in the same lab environment. It creates a password-required Ubuntu user and a guest-only Git repository on the secondary machine, temporarily registers an extra alias, restarts guest nginx and exercises provisioning and retirement of a fresh static website. Run sequentially because the main lab bootstrap replaces the registry. The temporary Mac password file is removed on exit. Delete the disposable guests after testing.

To test credential storage separately, run the following in the same private lab directory. The test creates and deletes an isolated keychain with random test data. It requires no saved user password.

```sh
swiftc -swift-version 5 -target arm64-apple-macos14 desktop/Credential.swift desktop/CredentialTest.swift -o "$LAB/keytest"
"$LAB/keytest"
```

For the optional worker and schedule rehearsal, install the PHP 8.5 CLI in the primary disposable Ubuntu guest, then run `bash scripts/admin-fixture.sh`. This creates a dedicated guest user, runs a synthetic worker, exercises cron and Supervisor, deliberately fails one update and checks recovery. The injected failure prints a traceback. Require the subsequent recovery message and a successful script exit.

The optional collector rehearsal requires an empty recovery guest. Run only on a fresh machine created by this lab. The fixture leaves synthetic records in that guest.

```sh
python3 scripts/evidence.py
COPYFILE_DISABLE=1 tar -cf - scripts/evidence-fixture.py dist/harbor-evidence.pyz |
  limactl shell harbor-lab-recovery -- bash -ec 'd=$(mktemp -d); cd "$d"; tar -xf -; sudo python3 -IB scripts/evidence-fixture.py dist/harbor-evidence.pyz'
```
