# Operating without the local panel

## Server-local monitoring

Select **Monitoring → Configure local monitoring**. Review HTTPS routes and exact initial response codes, service units, worker names, scheduler marker paths and thresholds. Save a version locally. The server-specific command references that immutable draft. Omitting `--confirm` validates without connecting. The terminal installation uses the existing SSH account and interactive sudo. The installer places root-owned files in /usr/local/lib/harbor, /etc/harbor and /etc/systemd/system. It does not edit sudoers or install backup jobs.

```sh
./harbor server:monitor --server=1 --draft=1
./harbor server:monitor --server=1 --draft=1 --confirm='EXACT SERVER NAME'
./harbor server:control --server=1 --action=nginx-test --confirm='EXACT SERVER NAME'
```

The fixed helper accepts nginx-test, nginx-reload, monitor and renewal-check. The reload runs nginx validation first and affects the shared service. Schedule it separately. The installer refuses unmanaged files and rolls managed files back on failed deployment. To stop the local timer use `systemctl disable --now harbor-monitor.timer` in an approved administrative window. Keep observation data and configuration. Apply a previous saved version to revert a configuration change while the managed timer is active.

Local mode neither calls an external alert service nor checks backup age. The timer checks every five minutes. Its private SQLite database stores samples for 30 days and incident changes for 90 days. The dashboard reads a bounded summary on scan, including the last 288 samples and per-route availability across retained samples. Gaps are not successful uptime measurements. The monitor cannot report an entire server outage until the next successful connection. Marker modification times indicate scheduler activity only. Verify real job completion separately. The unit exposes home directories read-only for legacy markers.

Keep the existing observation interval running while reviewing operational evidence. Add the independently enrolled domain names to renewals and the Certbot timer to services. Verify all worker and route coverage before starting the seven-day observation. A failure, configuration change or gap over 15 minutes resets progress. File recovery and notification delivery are outside this phase.

## Existing TLS takeover

Use the standalone `takeover.py` only for an approved single-site nginx window, after successful staging, separate live issuance, verified domain ownership, enrollment and timer setup. Install the reviewed file as /usr/local/lib/harbor/takeover.py and renew.py as /etc/letsencrypt/renewal-hooks/deploy/harbor, root-owned mode 0700. Use the same basename for the enabled symlink and its target. Keep the enrollment JSON in /etc/harbor/renewals.json root-only. Match each lineage to the exact ordered list of names in the command. Do not mix proxied origin certificates or wildcard bindings with this workflow.

Run the preview shown under **Certificates → Take over certificate renewal**. Check the original config digest and rollback paths before repeating with `--confirm DIGEST`. The switch checks trust and SANs, preserves the old configuration in /etc/harbor/tls-switches, and invokes the hook to verify each served SNI fingerprint. It restores the prior config on failed activation unless an overlapping edit requires manual reconciliation. A successful switch is recorded separately from an actual renewal. Verify externally before retiring old schedules. For manual recovery restore only the matching preserved config, test nginx, reload and verify previous fingerprints. Stop the replacement schedule for that lineage before restoring the old authority.

## Optional backups and external alerts (deferred)

These older instructions apply to separately configured backup and external monitoring installations only. They are not prerequisites for local mode.

## Configuration

Use a prepared Ubuntu host with Python 3, systemd, restic and the native MySQL client tools. Keep configuration root-owned in a private directory at `/etc/harbor` with directory mode 0700 and file mode 0600. Keep credentials and webhook URLs outside the checkout. The backup service runs as root. Review the unit files, executable, source paths and off-host repository policy before installing them.

Create `continuity.json` with the following shape, replacing all examples.

```json
{
  "paths": ["/srv/example/shared", "/etc/nginx"],
  "mysql": ["example"],
  "routes": {"https://example.org/": 200, "https://example.org/sign-in": 302},
  "webhook": "https://alerts.example.org/endpoint",
  "hostChecks": true,
  "heartbeat": "https://monitor.example.org/unique-check-id",
  "workers": ["queue:queue_00"],
  "schedulers": {"site": "/var/lib/site-heartbeats/scheduler-ok"},
  "retention": true,
  "checkLocalBackup": true
}
```

- List absolute, real source directories. Include shared application files, uploads, required configuration, credentials needed for recovery, cron and worker definitions as appropriate. Restic preserves symlinks. Include their actual targets. Keep the repository, backup credentials and temporary dump directory outside the selected trees.
- The MySQL job creates a private temporary logical dump per schema. It requires local dump privileges, enough disk and transactional tables. Avoid schema changes during backup. It does not copy user grants, replication state or PostgreSQL. Record grants and account recovery separately. Use an empty array only for a host without MySQL dependencies.
- Define `RESTIC_REPOSITORY`, `RESTIC_PASSWORD_FILE` and any required backend authentication in `backup.conf` using systemd EnvironmentFile syntax. Initialize an independent, encrypted, off-host repository once. Keep recovery keys separately. Use protected retention and separate maintenance credentials. With explicit `retention: true`, the backup job runs Restic forget and prune after a successful repository check. It filters by local hostname and the harbor tag, groups by host to account for varying dump directories, and keeps seven daily, four weekly and six monthly snapshots. Use a dedicated repository and stable hostname. Preview with `restic forget --host "$(hostname)" --tag harbor --group-by host --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --dry-run` before enabling. For an append-only backup account omit retention and schedule the policy under separate maintenance credentials.
- The webhook receives JSON with a text field and must return 2xx. The monitor verifies HTTPS and the exact first response without following redirects. It alerts at 30 days to expiry, on unexpected responses, connection failure and backup age over 36 hours. It repeats unresolved incidents daily and reports recovery. Run an additional monitor on an independent host with checkLocalBackup false to catch entire-host outages. A monitor on the application server cannot report its own power or network loss.

### Monitoring coverage

Use the exact Supervisor process names from the SSH inventory. Point each scheduler check at a regular marker updated only on successful execution, outside /home because the unit protects home directories. Missing markers and markers older than five minutes alert. A running process does not prove a queue is draining. Review queue completions independently.

Host checks measure the root filesystem at 85 and 95 percent and memory at 95 percent for three samples. Public TLS alerts escalate at 30, 14 and 7 days. Configure the heartbeat endpoint to accept HTTPS GET and deliver email after 15 minutes without a check. The separate incident webhook accepts JSON POST. Prove a complete outage with an external route check and verify both email delivery and recovery before cutover.

Keep worker names, scheduler labels and route hostnames non-sensitive. These appear in root-published incident summaries. The summary retains the last 288 samples and 30 changes. The observation clock requires host checks, a heartbeat and backup freshness. Failures, configuration changes and gaps longer than 15 minutes reset it. Confirm the full scope and external records separately. It cannot certify independence on its own.

## Installation and rehearsal

1. Confirm no existing jobs would duplicate backups or alerts. Install `continuity.py` as a root-owned regular file at `/usr/local/lib/harbor/continuity.py` and both service/timer pairs and the harbor-verify@.service template in `/etc/systemd/system`. Create /var/lib/harbor-status as a root-owned directory with mode 0755 before the first monitor run. Check with `systemd-analyze verify` and reload the systemd manager.
2. Run `harbor-backup.service` once. Require successful status and a tagged snapshot in the intended repository. Confirm backup logs and credentials are private. The repository check verifies structure. Test an actual restoration separately.
3. On an isolated recovery host, list snapshots tagged harbor. Restore a specific snapshot ID using `restic restore ID --target NEW_EMPTY_DIRECTORY --verify`. Verify required files, permissions and targets. Find each named SQL dump under the restored var/lib/harbor-continuity tree. Import into an empty isolated schema and check representative rows, migrations and application behavior. Never direct this drill at the live schema.
4. Trigger a controlled failing check on a fixture and verify alert delivery, duplicate suppression and recovery. Confirm backup-failure alerting independently. The timers run a nightly backup after 02:15 local time with up to 15 minutes jitter, and monitoring every five minutes.
5. Enable and start both timers after review. Verify their next runs and inspect their services after scheduled execution. Rescan the server in Harbor. Confirm continuity during the seven-day observation period through independent records. To stop the schedule, disable and stop only these two timers. Preserve repository contents and recovery material.

The job publishes snapshot IDs, times, retention policy and raw data bytes in a root-owned summary under `/var/lib/harbor-status`. The SSH user can read this metadata. Keep credentials, paths and dump contents private. With the same Restic environment, local hostname and sufficient scratch space, `python3 -IB /usr/local/lib/harbor/continuity.py verify FULL_SNAPSHOT_ID` verifies a file restore under the private state directory and checks for database dumps. The restored copy is temporary. A separate isolated database import remains required.

### Manual terminal jobs

From the packaged Harbor directory substitute the saved server ID. Use the commands in server settings, monitoring and backups. Only the interactive remote sudo prompt receives the password.

```sh
./harbor server:audit --server=1
./harbor server:continuity --server=1 --job=monitor
./harbor server:continuity --server=1 --job=backup
./harbor server:continuity --server=1 --job=verify --snapshot=FULL_64_CHARACTER_ID
```

Backup executes the configured retention policy. Monitor sends configured notifications. Verification uses a new temporary directory and serializes with backup. It requires the estimated restore size plus at least 1 GiB or 10 percent of the filesystem, whichever is larger. It never imports into the live database. For larger restores use a separate recovery host. After a disconnect, check the systemd job before retrying. Scan again to retrieve published evidence.

## Independent certificate renewal

1. Confirm domain control and map every SAN, existing certificate path, enabled site and renewal authority. Check the root audit for Forge references. Treat script markers as clues. Verify the actual jobs and logs before changing ownership. Exclude unrelated sites and shared certificates with unapproved names.
2. On an isolated equivalent first, serve the HTTP challenge directory from the intended webroot. Enroll a dedicated Certbot lineage with the webroot authenticator. Test against staging before issuance. Keep the prior configuration and certificate intact. In a reviewed window point the selected nginx site at the new lineage's fullchain and private key, test nginx, reload and verify all names before retiring the prior schedule.
3. Create root-only `/etc/harbor/renewals.json` mapping each exact lineage name to its SAN list, for example `{"demo.test":["demo.test"]}`. Install `renew.py` as a root-owned executable under `/etc/letsencrypt/renewal-hooks/deploy/harbor`. Only enroll DNS names served on loopback port 443. Enable the Certbot timer. Test the renewal path and inspect service logs. The deploy hook tests nginx before reload and compares each SNI leaf to the renewed fingerprint. The scanner independently checks trust and public availability. A dry run alone cannot prove a live renewal.
4. If testing or verification fails, retain the previous working material, restore the previous nginx references, test, reload and verify served fingerprints again. Re-enable the previous renewal authority only after disabling the replacement for that lineage. Keep proxied private origin certificates separate from public validation.

Run local checks with `python3 -B -m unittest discover -s ops`.

## Replacing reset-based PHP workflows

Use [php-release.sh](php-release.sh) in a new PHP 8.4 candidate with shared environment and storage links. Supply a verified, schema-scoped account whose name matches its database and select `production` or `telescope`. The latter installs development dependencies and runs the separate package migrations. The script checks the effective write connection before migrations. It assumes trusted application code and previously verified grants.

The recipe refuses pending migrations. Rehearse any schema change separately. The frontend build requires an npm or Yarn lockfile. Test a restore and rehearse before activation. A failed migration can leave schema changes behind. Do not retry blindly. Keep external triggers paused until the replacement is verified. Activation and any exclusive worker restarts belong to the release manager. No sample data or default login is created.

For a non-production check, run the embedded PHP connection check inside an isolated copy using its test schema name, then repeat with a deliberately incorrect name and require exit status 3. Run this before any migration test.

The deploy hook uses system trust and checks the requested hostname on loopback. After verification it publishes only the public leaf at `/var/lib/harbor-status/leaf-LINEAGE.pem` for unprivileged inventory. Keep the full Certbot tree private. A switch requires a new successful receipt for every name matching the issued fingerprint. A stale receipt or a hook that silently skips the lineage fails activation. After a rollback compare the served fingerprint and active configuration before interpreting old receipts.

### Certificates shared by an apex and www redirect

For a single apex server block with a separate www redirect, use the reviewed version of `takeover.py` with the apex first and www second. Pass `--redirect /etc/nginx/forge-conf/.../before/redirect.conf` or the matching `ssl_redirect.conf` when the last block in that file handles www. The original bindings must use the same certificate and key. Review both preview digests. Apply with `--confirm SITE_DIGEST --redirect-digest REDIRECT_DIGEST` only after staging, live issuance for both names and a renewal dry run. Verify the public chain and redirect destination for www and the application response on the apex.

The helper preserves a second receipt named `SITE-www-REDIRECT_DIGEST` in the same root-only directory. A failed hook restores both bindings before reloading. For a manual rollback restore both files together. If the redirect file also serves HTTP validation, distinguish the original pre-enrollment file from the later version containing the challenge location. Leave the validation location available for any active lineage. Check exact file hashes before restoring. Never apply the helper to a shared provider wildcard.

## Operational health

Choose a server and open **Operational health**. The report combines the latest local observations, actual release paths, deployment records, timer evidence and scoped operator attestations. A full scan is needed within 15 minutes. Record only a private verification reference. Project evidence is tied to the project mapping and observed revision. Reopen an entry to append a revocation. Manual operational evidence expires after 90 days. Owner-confirmed provider history is permanent. The report is advisory and never disconnects the provider.

Use GET and POST on `/servers/{server}/readiness` for the report and append-only manual checks. POST accepts the displayed group scope, projectId (zero for server), key and reference or revoke. Calculated checks cannot be overridden. Download the operational summary and supporting inventory through `/servers/{server}/handover`. Keep the export private.

Stage monitoring with observation disabled first. Include every application and alias with its actual expected first response, every enrolled hostname, supervised process, scheduler marker and critical unit including certbot.timer. Scan after installation. After release, inventory and operator checks pass, install a fresh version with observation enabled. The CLI allows scheduled renewal, offline testing and billing review to finish during or after observation. Real rotation remains required for sign-off.

The renewal hook checks the timer's monotonic trigger, service start, invocation ID, process ancestry, exact unattended Certbot command, changed DER fingerprint, nginx reload and trusted SNI response. A manually forced renewal, a dry run or a prior hook record without that proof cannot establish independence. Different service commands need separate review. Keep the prior executable before installing the updated hook. Monitor the timer, the last service result and each enrolled origin. Configuration drift in the monitored nginx, cron, Supervisor and enrollment files resets the interval. A missed check exceeding 15 minutes also resets it.

## Reviewed Terminal operations

Use the generated commands in the server or project section from the packaged directory. Each `server:admin` call selects the saved server and an allowlisted task. Projects are resolved on that server. Enter sudo through Terminal. Confirm the exact task only after reviewing the target. Commands record completion or failure, without storing terminal output or credentials.

- Project Services supports starting, stopping and restarting Supervisor programs whose directory and owner match the release. Harbor-created worker groups use a queue and process count. Existing unmanaged definitions are protected.
- Project Scheduler manages named Laravel schedule entries in /etc/cron.d. Verify no competing schedule before adding one. Project Domains supports PHP-FPM version review for an exclusive configuration and staging or due renewal checks.
- Server Databases supports matching MySQL schemas and localhost users and scoped data grants. User creation starts locked. If interrupted, inspect the account and schema before resuming. No automatic data deletion.
- Maintenance reviews an individual installed package and invokes the package manager interactively. Confirm recovery availability before proceeding. Service restart is limited to known units. Security only allows inbound web service rules. Keep console recovery accessible and record the original policy.

After any interruption, inspect current state before retrying. Managed configuration receipts live in /etc/harbor/history. Restore only the matching reviewed version, validate it with the relevant service and verify the resulting application. Package updates and account changes have no automatic undo.

### Existing Laravel MySQL schemas

Select the project and open Databases. Run the displayed server:admin command from Terminal. Verify the host, schema, revision, release paths and linked processes before confirming. The project must have a paused trigger and a known previous release. Run one project at a time with competing changes paused.

- db-isolate combines staging, activation and verification. Alternatively use db-stage, then db-activate and db-verify. Staging creates two localhost identities scoped to an existing schema. The runtime has SELECT, INSERT, UPDATE and DELETE. The migration account adds schema privileges and stays locked between reviewed uses.
- Activation changes only DB_USERNAME and DB_PASSWORD in the shared environment. Both cached configurations must agree on the prior login and match the rebuilt configurations apart from credentials. Drift stops the switch. Resolve the cause before retrying. Check both HTTPS and linked Supervisor workers. Refresh inventory.
- db-migrate unlocks the migration login for a separately reviewed Artisan run on the current release. Review all pending SQL first. Afterward verify that the account is locked and run db-verify again. A release switch cannot reverse schema changes.
- db-recover restores the previous login on the original release pair. For a partial change or an interrupted session, inspect the root-only receipt in /etc/harbor/database, check account locks, caches, symlinks and workers first. Never share receipt contents. Do not retry creation over a pending receipt or revoke the original login. Verify service health and request a new review after recovery.

### Repository identities

In the mapping editor enter only a harbor-prefixed key basename for GitHub SSH. The file must belong to the project owner in ~/.ssh with no group or other access. Harbor disables agent and connection sharing, ignores SSH configuration and requires an existing trusted host key. Check revision preview and an isolated fetch before recording evidence. Empty selection retains default access. The project owner and any code running as that Unix account share file access, so use read-only repository-specific credentials.

A scheduler policy records intent locally. Changing it does not edit cron. Compare the observed schedule and processing evidence after any deployment.

For several reviewed projects on one server, db-isolate accepts --projects=ID:SCHEMA,ID:SCHEMA instead of --project. Supply up to ten distinct existing schemas and project roots. One interactive sudo session still asks for each project's typed confirmation after its preflight. A failure stops the sequence. Harbor imports the completed receipts when the session ends. After interruption refresh inventory and verify the last attempted project before retrying only the unstarted projects.

For a parallel PHP deployment with a retained in-place checkout, database isolation validates the recorded sibling root, Git revision and shared environment and storage targets. Activation, verification and credential recovery cover the original cache as well as both Harbor releases. If the original checkout has moved or drifted, reconcile the recovery layout before proceeding.

## Monitoring review and change control

Use **Load live configuration** after unlocking administrator access. The editor labels the loaded copy, saved versions and unsaved edits. Save a version, compare it with the server, then review the native approval. Removing checks needs separate approval. If another installation changed the file in the meantime, load the latest version before reapplying your edits. Terminal installation is for initial setup only. Use the reviewed desktop or MCP workflow for replacements. Monitoring history stays on the server.

## Optional independent outage probe

Copy only outage_probe.py and an explicitly selected list of public URLs and expected first responses to an independent host you operate. Never copy the Harbor profile, credentials or full server configuration. No subscription or service is enabled by Harbor. A minimal routes.json contains `{"https://example.org/":200}`.

Run `python3 outage_probe.py <routes.json` there. To monitor continuously, schedule that command on the independent host every five minutes with a four-minute job timeout. Configure your own job runner to notify you after two consecutive failures and on recovery. Exit 0 means healthy, 1 means an unexpected HTTP, connectivity or TLS result, 2 means invalid input, and 3 means redirect review. Route results are JSON. Keep redirect review separate from outage notifications. A separate observer can detect a failure even when both the desktop and managed host are down.
