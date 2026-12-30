# Harbor desktop and Codex

## Daily use

1. Choose a server. Review **Needs attention** and recent activity. Use ⌘K to find a resource or action. Unlock administrator access in the native window and refresh inventory for private checks. A locked background scan cannot establish that a database or schedule is absent.
2. Choose **Websites**, then a website. **Deploy Now** resolves the published branch and checks the saved workflow. Review changes to settings and migrations before proceeding. A new workflow can require an initial reviewed deployment. Laravel Go with PostgreSQL needs the local checkout to build its pinned archive.
3. Follow Activity through the health check. If interrupted, inspect the active release, running services, route and recovery target before retrying. Rolling back application code does not reverse schema changes.
4. Review sensitive changes in the native dialog. Use the existing administrator session for supported actions. Lock after use. The standalone command utilities remain available for recovery. Never put passwords in a project file, ticket description or agent request.

## Connect and discover

Choose Servers → Add server. Use an SSH alias, an agent identity or a private key path. An empty user follows OpenSSH configuration. Existing connections keep their verified remote identity. Compare an unfamiliar host fingerprint with the provider console before approving it in Harbor. A changed identity requires separate investigation.

Ubuntu and Debian support managed operations. Other Linux hosts can provide inventory. A host without /usr/bin/python3 returns basic resource and tool data. Install Python 3 and sudo through the provider console for full discovery. Open Optional server tools to review missing Git, nginx, Supervisor, Certbot or cron packages. Review every dependency. Services may start automatically. No packages are installed during discovery.

Websites shows detected nginx projects and local Git or release directories alongside managed sites. Review the root, ownership, repository, branch, runtime and external deployments before saving a mapping. Files under nginx conf.d need separate confirmation that nginx includes them.

## Follow work

The live panel follows tasks across pages. Expand the history for elapsed times and milestones. It displays fixed stage descriptions and never streams raw shell output or authentication dialogs. The rolling session feed keeps up to 100 milestones per task and the latest 60 tasks plus any still active. Open **Activity → Recent tasks** to revisit the latest 150 records in SQLite. Expand a task for timing, initiator and the last known step. Codex can request `get_operation_events` with either a numeric `operationId` or the string `task` returned by live activity. Each record keeps up to 100 milestones.

The Mac must stay awake and Harbor must stay open for local work. You can leave a page while Harbor runs a reviewed task. Use **Cancel** while a task is queued, or decline the native review before authorizing a change. Once execution begins, check the result before taking further action. Harbor keeps transient result payloads in memory for five minutes after completion. A lost browser response does not imply failure. On restart Harbor marks unfinished local work interrupted and checks existing deployment records without resending uncertain remote commands. Verify the active revision, website and services before retrying. Resume a website from its existing plan.

A locked scan retains the previous successful private inventory. Use **Unlock sudo and scan** to refresh outdated checks. Installed units can be unloaded. Replaced services require a matching active and enabled replacement. A private profile entry named `publicHTTP:<previous-host>` maps a retired route to its successor. A healthy TLS response and detected checkout revision must both be present in the new scan.

Download a private inventory and recovery guide from server settings. Keep reviewed historical mappings in the existing profile. Server-local monitoring, deployment-only local backups and certificate evidence remain active.

## Connect Codex

Open Harbor once with Codex installed. Harbor registers its local tools automatically. If Codex does not load the tools on first registration, restart Codex once and return to the same thread. Calling a tool starts a closed Harbor in the background. After a disconnect, check Activity before repeating a command.

Harbor sends critical incident and recovery notices automatically while it monitors servers. New notification permissions use quiet delivery to Notification Center. Harbor respects existing macOS permissions.

The bundled service speaks MCP over standard input and output and contacts the running app through its private local socket. The reusable harbor-deploy skill describes the tool sequence. The bridge cannot grant trust or read saved passwords. To authorize automatic operations, select **Trust this server** in its header and confirm the SSH account, host and port in Harbor. Harbor verifies sudo before it saves the credential and trust record in Keychain. This authorizes connected agents to run arbitrary commands as root, make destructive changes, and receive filtered output while Harbor runs and the Mac is unlocked. Filters may miss secrets. Keep secrets out of commands.

Harbor reconnects on demand after idle expiry, reopening the app or unlocking the Mac. **⌘L** pauses access. Use **Resume** to reactivate it. Under **Access**, replace a rejected password, revoke trust while keeping the password, or revoke and forget it. SSH configuration and known-hosts changes can invalidate saved access even when another host changed. Check the target before trusting it again. When macOS denies silent Keychain access, use **Resume** or **Replace password**. Builds signed with different identities may need Keychain authorization again.

Untrusted servers still require manual approval. Verify the specific target and revision shown on the Mac. A ticket expires in ten minutes. Request a fresh plan after a rejection, configuration change or expiry.

Try asking Codex to inspect this repository, compare its published revision with Harbor and prepare a deployment for review. Review Activity and verify the resulting route and revision. Agent logs expose bounded step summaries. Agent fixes currently cover renewal tests and renewal when due.

## Add a website

Choose **Add Website** or ask Codex to detect a checkout under ~/Developer. Use a regular Git checkout with a published branch and a supported origin. Review the detected Laravel PHP, Laravel Go, Laravel Go with PostgreSQL, static, Next.js export or Next.js server configuration. Confirm the server and domain. Repository access may require adding a public deploy key. Provide missing secrets through Harbor. Confirm DNS, HTTP routing, HTTPS, application health and recovery independently.

An optional harbor.yaml accepts a restricted, flat format. For example, a Laravel PHP site can declare

```yaml
version: 1
domain: example.org
php: 8.4
workers: 1
scheduler: false
```

Only version is required. Workers range from 0 to 8. For Laravel Go use postgres: true to select PostgreSQL. Omit php outside Laravel PHP. Use one setting per line. Duplicate or unsupported fields, commands, secrets and approval overrides are rejected.

## Three releases and uninterrupted Go deployments

After a successful deployment Harbor keeps the live release, its rollback target and the newest remaining recognized release. Release age uses Linux creation time. A rollback does not prune. Unknown directories, linked releases, unexpected owners, mounts and detected persistent local data require review. Keep application data outside release directories. The retention policy is for disposable deployment builds. The original in-place checkout is outside this policy.

For existing PostgreSQL Go websites, Harbor starts a temporary web unit on a second loopback port. It verifies the listener belongs to that unit and checks /up. nginx switches traffic to the new process before the primary process restarts. Harbor waits for old nginx workers to drain, verifies HTTPS, refreshes the primary web and queue services, then returns traffic to the primary and drains again. Schema changes require separate compatibility review. Old clients may still need assets from earlier releases.

If the SSH session is interrupted, check Activity, the live link, nginx upstream and both systemd units before retrying. Keep the candidate running while any nginx worker may still route to it. Verify the desired release on the primary port, validate and gracefully reload the original nginx site configuration, wait for the prior workers to exit and verify public health before retiring a stranded candidate. Never switch the database during recovery.

## Local backups

Expand a website under **Website recovery** to find its latest verified snapshot with a readable key. A database export requires the matching application revision, environment and uploads for complete recovery. Release archives exclude shared storage, dependencies such as node_modules, symlinks and environment files. Restore a copy and check any database separately before authorizing production changes. An export fragment older than a day is flagged for manual review. Harbor never removes it automatically.

Use Verify on an individual snapshot to test a disposable isolated restore without retaining a copy. Review all sites checks saved snapshots first, then asks each eligible site for a fresh encrypted export and tests it on this Mac. The combined run requires administrator access and native approval. No production restoration, scheduled backup or pruning is part of this check. A missing key requires recovery before verification. An unsuccessful test removes the previous verification receipt.


Use **Backups** on the selected server to inspect snapshots or create one manually. Codex uses the same exporter through `plan_backup`. Harbor takes a snapshot before dispatching a new deployment for an existing release. First creation has no earlier release. Emergency rollbacks do not create another snapshot. No scheduler is installed.

- Harbor exports an isolated MySQL database for PHP or a PostgreSQL database for a managed PostgreSQL site. These dumps exclude uploads and application files. Static sites, Next.js and other Go sites archive regular release files. The archive excludes dependencies in node_modules, Git metadata, environment files, links and shared storage. Supported Laravel Go SQLite projects include an online copy of the shared database. External services need their own recovery procedures.
- Encrypted files live under `~/Harbor Backups/server-<id>`. The matching age identity is in `~/.harbor-recovery/<filename>.key`. Preserve the recovery keys separately. Loss of this Mac can lose both copies.
- Every new backup must decrypt, pass gzip integrity checks and restore in a private encrypted temporary APFS volume before a release proceeds. This requires local space for an 8 GiB sparse volume, the uncompressed dump and restored data. Database restores use Homebrew mysql@8.0 or postgresql@18 with private sockets, no network listener and a scoped import account. The regular services remain separate.
- **Restore copy** opens a native review and requests a new image passphrase. Keep this passphrase separately. Open the resulting Recovery.sparseimage in Finder. Use restore.sql or the restored website directory for recovery. Production is unchanged. Check business totals and integration behavior before any separate live restore. Earlier snapshots display as unverified until tested. Deployment links are recorded for new backups.
- **Review retention** offers all, 3, 7, 14 or 30 verified deployment snapshots per website. The default keeps all. After a successful backup test, older qualifying files move to Trash. Space is reclaimed when the owner empties Trash. Manual backups, unverified files, missing-key snapshots and recovery keys are excluded.

## When deployment checks need attention

Expand Step history to see the file and recommended correction. Harbor runs routine release checks without a separate verification request. For Codex, **Unlock and continue** resumes the pending check if the Mac session is unlocked within 45 seconds. Unlocking is separate from approval of the pinned revision. If the wait expires, request a fresh plan.

A blocked plan returns the project, task, specific blockers and a resume tool with arguments. No execution ticket is issued. Migration diagnostics include both commit hashes when available and approved filename patterns only. These diagnostics cannot authorize a migration. After addressing the cause and publishing the reviewed changes, run the plan again. An unknown execution outcome requires reconciliation through Activity before any retry.

## Reviewed MySQL migrations

Deploy Now and Codex use the same release plan for existing Laravel PHP sites with verified Harbor database access and matching SSH and project owners. The approval includes the revision, tables, columns, defaults, indexes and backfills. The Git tree is checked again after build. The migration account is locked outside the change and its credentials are never passed to project PHP.

The compiler accepts up to six new, ordered Laravel migration files with standard anonymous classes, typed callbacks and no executable down method. Each table may be defined or extended once per batch. Existing tables accept nullable columns and zero-default integers or booleans. New tables support id, timestamps and explicit foreignId references. Single-column indexes and nullable unique additions are supported. Standard decimal, char, string, text, integer, date, time, JSON and UUID declarations are recognized. See the fixtures in actions/remote/schema_test.py. The readable approval is limited to 1,200 characters.

Backfills are restricted to a correlated rounded sum of absolute coalesced values into a newly added nullable decimal. Triggers or automatic timestamp updates block that change. Review write traffic before approving. Use a quiet window for busy sites. The schema check and previous-release HTTP probe do not exercise every possible application write. Edits to migration history, destructive commands, arbitrary SQL and unsupported expressions require separate review.

After a successful rehearsal the server compares the Laravel ledger, checks the expected absence of new columns, applies the approved changes, verifies ledger entries and checks the previous release before activation. MySQL commits schema changes separately. After a partial failure, inspect the account lock, exact columns, indexes, data and migration batch before any retry. Never blindly replay a migration. Code rollback retains database changes.

## Mac administrator unlock

Use Keychain authenticates the Mac owner. macOS controls a separate permission dialog for each saved item. **Always Allow** remembers the app’s signing identity for that item. Idle timeout, Mac lock and quitting still end the administrator session.

### Keep Keychain access across personal Mac updates

On the Mac that builds and runs Harbor, run `bash scripts/local-signing.sh` once. The script creates a ten-year personal code signing certificate, imports the key as non-extractable into the login keychain and saves its public fingerprint in `~/Library/Application Support/Harbor Signing/identity`. It does not change system trust settings. Only use this on a trusted build machine. Allowing codesign to use this key lets other processes running as your login invoke codesign with it. Protect your Mac login and only build trusted source.

Use `bash scripts/desktop.sh --production` for updates. The build reuses the pinned identity and fails if the key is unavailable. Keep both the pin and Keychain identity. A new Mac, replacement key or changed signing requirement can require fresh consent. If macOS prompts on the first build, **Always Allow** for codesign and the Harbor Local Code Signing key remembers the signing decision. When migrating from an ad hoc build, existing items may each need **Always Allow** for Harbor once. Only grant it to a build you trust. On first authorized use, the locally signed app saves each legacy item under its v2 Keychain service, verifies the saved bytes, then removes the v1 entry. Keep installing at the same path. Older builds cannot see migrated credentials. Avoid switching back to ad hoc builds on a live profile.

The local build includes a signed `HarborKeychain` helper. Harbor verifies its identifier and certificate before launching it. The helper requires a live parent signed with Harbor’s identifier and the same certificate. It only handles one operation at a time through private pipes. Server and site secrets never appear in command arguments. Choose **Always Allow** on first access for this helper if you trust the installed build. UI and Go service changes do not change the helper’s code hash. Changes to the helper, Swift toolchain or signing key can require another Keychain approval.

An explicit `HARBOR_SIGN_IDENTITY` overrides the local selection. Development and lab builds do not automatically use the personal key. Without setup, builds remain ad hoc. The personal identity is for local use only. Distribution still requires Developer ID signing and notarization.

## Verification

Run the standard Go, vet and frontend checks. Enable HARBOR_TEST_RESTORE=1 to run disposable encrypted restore tests. The dedicated three-VM check-lab.sh harness includes a static release and MCP deploy/rollback test with a fixture-only native approval responder. The password fixture registers a fourth alias on the secondary VM. Run it after registering the three hosts. scripts/release-fixture.py exercises the release runner on the recovery VM with prebuilt framework fixtures and a test-only configuration binding. scripts/test-overlap.py samples HTTPS during handoff and recovery.

## Intentional Laravel rebuilds

A modified or deleted deployed migration still blocks an in-place update. Codex receives file-specific remedies, a read-only diagnostic tool and two alternatives. Prefer a new forward migration if the live data must remain visible. For a deliberate clean start, open **Review a separate empty database** or call `plan_rebuild` with the exact project and both full revisions returned by `plan_deployment`. Planning alone cannot queue a release.

This path is for an existing HTTPS Laravel PHP application with isolated MySQL access, no linked workers or schedules, a PHP 8.3+ runtime, Composer, npm, Vite and standard Laravel database cache and sessions. Review any application-specific environment, queues, mail, uploads and external integrations separately. The fixed build disables Composer plugins and installer scripts, uses synchronous queues and in-memory mail, and never copies legacy secrets into the new application. Use a separate staging website if those assumptions do not fit.

1. Fetch the exact candidate into a clean, trusted test workspace. Run its migrations against a disposable, socket-only MySQL 8 instance with a new schema ending in `_ci`. Use a scoped login. Validate application-specific behavior with synthetic data and roll back all fixture writes. Check that the migration set contains no seeds, triggers, stored routines or unrepresented data requirements.
2. Run `python3 scripts/capture-rebuild.py SOCKET SCHEMA LIVE_SHA CANDIDATE_SHA CHECKOUT OUTPUT` with the disposable MySQL client on PATH. The tool expects a local lab administrator on the specified socket. Review the generated empty table definitions, foreign keys, migration names and source hashes. Store this private artifact at `~/Library/Application Support/Harbor Rehearsals/LIVE_SHA-CANDIDATE_SHA.json` with owner-only permissions. Never commit it. The artifact records schema structure, not proof of behavioral test coverage. Only the narrow table grammar accepted by the runner is supported.
3. Review the empty-site consequences with the owner. The approval includes the database identifier, both commits and the digest binding the rehearsal to the saved website. Changes require a new plan. The existing database gets an encrypted, restore-tested local backup. Harbor creates new storage, a separate database, a new key and new scoped logins. Only the schema account creates the rehearsed tables and matching initial migration records. It stays locked outside that step. PHP receives runtime credentials for configuration caching. No migration PHP is run as the schema administrator.
4. Verify HTTPS, the actual release, session writes, assets and the recovery target. No users, uploads or history are imported. The original checkout stays protected within release retention. Immediate rollback switches the release link to the original cached configuration and storage after checking both identities. Subsequent ordinary rollbacks follow deployment history. Data written after a switch remains on the database where it was created.
5. On a partial failure inspect the live link, the receipt and account lock, the separate storage directory and the active route before any further action. Harbor never drops a database or automatically retries an uncertain cutover. Preserve isolated artifacts for review and rehearse a corrected revision when required.

## Database-only Laravel migration history

For databases with legitimate historical rows whose files are absent from the deployed Git tree, use an optional versioned manifest at `database/harbor-legacy-migrations.json`. Keep it outside Laravel’s migrations directory. A minimal example is

```json
{
  "version": 1,
  "migrations": ["2019_01_01_000000_create_archived_table"]
}
```

Compare a verified isolated restore with the **deployed** revision first. Investigate every difference. The manifest contains only the proven extra migration names, without extensions, SQL, database values or secrets. Preserve every deployed migration file byte for byte. Never use the manifest to excuse a deleted file, skip a new migration or hide a missing ledger entry.

Harbor reads regular Git blobs at the pinned revisions. It rejects duplicate JSON keys, unknown fields, invalid names, duplicate names, overlap with migration files, removed declarations and non-regular files. The file may contain up to 64 names and 8 KiB. Keep the complete approval summary within 1,200 characters. Split larger reviews into smaller additions as needed.

The first declaration and each edit require the owner to approve the full list and expected totals in Harbor. The plan binds the exact manifest blob, both commits and the expected ledger digest. A declaration-only release checks history without unlocking the migration account. For an additive update the restored backup and live preflight must contain exactly the deployed filenames plus declared names. Every successful addition is checked against the full updated set. Harbor never runs SQL for historical names or inserts those rows.

Treat any mismatch as a stop. Compare the latest backup and deployed revision before changing the declaration. Investigate unexplained entries, missing rows, duplicates and partially applied changes separately. Code rollback retains the new table and ledger entry. Verify compatibility before rolling back and reconcile the advanced ledger before any subsequent deployment.

## Preparing a fresh server

Start with a VPS you have already created. Choose **Add server → Provision a fresh server**, verify the SSH identity against your provider console and open **Software**. Use **Connect an existing server** for any machine with websites, databases, containers or custom firewall rules. A fresh setup targets Ubuntu 22.04 or 24.04 and Debian 12 or 13 on amd64 or arm64, with systemd and key-based SSH.

Review each stage in the Mac app. A root connection creates a new administrator named harboradmin using the authorized public keys from root and a password entered in the native dialog. An existing account needs sudo. Harbor rechecks the new login and sudo access. A separate review refreshes package indexes. The base review lists apt changes, timezone, nginx, cron, Certbot, monitoring, automatic security updates, SSH policy and firewall rules. Public-key SSH on the actual server port, HTTP and HTTPS remain available. Direct root and password SSH logins are disabled. Keep provider console access available during setup. Harbor schedules a three-minute recovery timer before applying the access changes and cancels it after an independent connection succeeds. Review any required reboot separately. The base monitor checks services before any website exists.

After an interruption, inspect **Activity** and **Software**. Check any pending access recovery timer before continuing. Harbor rechecks installed services, package state and boot identity. An unresolved package transaction, changed account, unsupported firewall or unverified reboot requires inspection. Never assume a missing response means no changes occurred.

## Adding application software

Use **Software** or **Add Website → Runtime** for separate, reviewed installations. Package availability depends on the configured distribution repositories. PHP includes Composer and a versioned PHP-FPM pool for each site. Select a PHP version available on the host that satisfies the project. Major versions 22 and 24 of Node.js and the dedicated pnpm, Yarn Classic and modern Yarn builds use isolated directories under /opt/harbor. Choose the distribution Node.js option for the system runtime. Harbor does not replace existing application runtimes to resolve a conflict. The MySQL-compatible package can resolve to MariaDB on Debian.

GitLab nested groups work with SSH and HTTPS checkout origins. Detected HTTPS origins become SSH URLs. Register only the displayed public key with read access. Verify the Git host in the site's SSH known hosts before resuming the pinned revision. For custom host names without a recognized provider, register the key directly in the repository settings.

New Laravel PHP websites support these additional version 1 manifest suggestions.

```yaml
version: 1
environment: staging
php: 8.3
node: 22
mailpit: true
meilisearch: true
workers: 2
scheduler: true
```

Development and staging default to captured email and require a dedicated database. Production excludes both development services. Debug mode stays off. Harbor previews empty setting names from the corresponding example template and falls back to .env.example. It never evaluates the template or imports its secrets. Provisioning generates the managed values once. Routine releases preserve shared configuration. Review application-specific settings before relying on the first release.

Use **Workers & services** on a managed site to refresh authenticated status. Mailpit retains 500 messages. **Open inbox** opens a read-only local browser session over SSH for up to ten minutes, ending when administrator access is locked. Clearing all messages needs separate approval. Reindexing requires an installed Laravel Scout package and a model such as App\Models\Product. Application rollback leaves captured mail and search data in place. Database backups exclude both. Retirement keeps private systemd state directories and shared binaries. Retirement archives the renewal configuration and removes monitoring entries for a verified, exclusively owned single-name TLS site. It keeps certificate and key material for recovery. Shared certificates, changed sites and the last renewal under active observation require separate review.

## Operational health

After a successful managed deployment, Harbor installs its local monitoring timer if missing and checks public HTTPS health, stable services, and certificate renewals. It runs the monitor immediately and verifies fresh results. Private previews and HTTP-only sites omit the public route. Existing checks and alert thresholds stay in place. A disabled timer, unmanaged configuration, conflicting response, or failed check produces a monitoring warning in Activity. The verified release stays active. Review the installed configuration and recent samples before changing any expectations.

Open a server and choose **Operational health**. Refresh report reads existing observations. Scan the server to refresh stale data. Compare actual routes and renewal names before replacing a monitor. A saved draft can predate today's websites. A Linux account or path named forge provides no evidence of an active external dependency.

Owner-confirmed provider history uses a durable local record scoped to the saved server. The local service command `server:record-forge-retirement --server=ID --confirm="Exact server name"` records the owner statement once. It records when confirmation was entered, never contacts a provider and never certifies any operational checks. The MCP bridge cannot create owner attestations.

Check **Website recovery** against each website. The latest snapshot, matching verification receipt, restore duration when available, readable key and previous release are distinct facts. Reverify a snapshot in Backups. A successful database test still requires an independent copy of the application revision, configuration and uploads for complete recovery. A code rollback preserves database changes.

Server monitoring continues with the desktop open. After seven days, use the [read-only evidence collector](laboratory.md) to review samples with the approved scope. Gaps over 15 minutes, failed samples and scope changes interrupt continuity. Track automatic rotation independently for every certificate alias. Allow the real timer to run.

For a separate offline test, finish active tasks, record the time and quit Harbor for at least 65 minutes. Reopen, refresh inventory and select an hour within the period when Harbor was closed. Harbor offers contiguous successful intervals from the latest 288 samples for the current monitoring scope. Changing the selection clears the confirmation. Verify worker processing, scheduled executions and route results before confirming. If the interval overlaps an open session, leave it unconfirmed and repeat the test. A server sample cannot prove the desktop was closed.

## Local recovery checks

Open Operational health → Website recovery. Verify recovery checks the latest local archives for one website. Verify all websites checks them sequentially with one native review. No connection to the server is needed for saved archives. The report keeps the database, private site archive and complete application rehearsal separate.

For an eligible Laravel site, select the optional application files checkbox to save a new private archive alongside an existing database backup. This requires a fresh scan, administrator access and a Mac review. Harbor first checks the database archive. It then reads the selected release as the site owner, stores the application code, local uploads, available environment and recognized job definitions in a separate encrypted archive, and reconstructs the files on an encrypted temporary volume. The code is never executed. No crontab, service or worker is started. The release and database snapshots may have different timestamps. Confirm application compatibility and any external object storage or secrets before relying on them.

Site files are retained as manual backups. Use Backups to restore a separate encrypted image on this Mac. Secure the keys independently. Missing environment files, links outside the expected layout, inaccessible job definitions or incomplete files can leave specific checks open. Harbor never treats a successful extraction as a dynamic application startup test.

## Privately staged Laravel production sites

Use an existing, connected administrator account. Ubuntu 26.04 supports reviewed software installation on amd64 and arm64. Fresh bootstrap remains limited to the versions in the SSH hosting guide. To install PHP 8.5 alongside 8.4, first verify that `update-alternatives --query php` reports `Status: manual` and `Value: /usr/bin/php8.4`. Review `php8.5` for the full runtime or `php8.5-fpm` for just the pool and its dependencies. Harbor checks the selected CLI before and after installation. If `/run/php/php-fpm.sock` points to another running pool in automatic mode, the review includes switching that socket to manual selection at its existing path. Harbor leaves the CLI selection mode alone. For each simulation and install, Harbor uses temporary APT preferences to exclude Apache and other PHP 8 minors and keep installed `php-common` and `php-json` versions. If no compatible packages exist, the plan stops without changing repository settings. Plans can include forward updates to matching PHP builds for the secondary runtime while its FPM service is inactive. Removals, unrelated upgrades and changes to other PHP versions remain blocked.

In Add Website, detect the published checkout. Harbor opens eligible sites without a Harbor password after first-release checks pass. To require a password, uncheck public access in Add Website or set `privatePreview: true` in harbor.yaml. To pin choices in the repository, use the optional settings below.

```yaml
version: 1
profile: laravel-production-v1
environment: production
php: 8.5
mailpit: true
workers: 1
scheduler: true
```

For manual MCP plans pass the same `php` and `profile` to `check_project_compatibility` and `plan_provision`. Review the returned blockers individually. Use `plan_runtime_action` with `action=start` for an installed inactive FPM unit, and `plan_software_install` for missing packages. Refresh inventory and check again. Register the public deploy key after approval and resume with the original options and provisionId. Inspect `get_provision_status` for the deployment operation and project ID. Never repeat an uncertain operation.

The profile requires Composer 2, both Composer and npm lockfiles, Node 22.12 or later, MySQL 8 and Redis. Harbor creates an authenticated loopback Redis instance with append-only persistence, a dedicated database and a private shared environment. The build uses npm ci with development dependencies and install-links, validates the configuration and leaves migrations to the release runner. Harbor recognizes provision/supervisor/default.sh and provision/crontab/scheduler.sh. Inspect these scripts and dependency hooks before approval. The worker timeout is 300 seconds and the Redis retry interval must exceed it.

## Deploy with defaults

Use `plan_autodeploy` with a checkout `path` and optional `domain` and `serverId`. Harbor matches repository and branch against saved sites and unfinished provisions. For new domains it can match DNS to a registered server. Ambiguous matches, missing hostnames and uncertain outcomes stop planning. Existing sites keep their configuration. An already deployed revision goes to verification.

For new production Laravel PHP sites with Composer and npm locks, Harbor selects the managed production profile, compatible PHP, MySQL, persistent Redis, a worker, a scheduler and authenticated Mailpit. Explicit repository choices take priority. The Desktop Detect action uses the same starter settings. Mail stays on the server. Find the preview user’s generated password and supported backup key in macOS Keychain under Harbor and the domain. Retain the backup key independently. Local encrypted account backups do not establish off-site recovery.

Execute one ticket at a time using the server’s trust policy. Wait for fresh inventory after installing software and call the planner again. After registering a read-only deploy key, reuse the same request to finish. Follow the deployment operation and check anonymous HTTPS, health and revision through `get_launch_readiness`. A public preview leaves application authentication and production attestations unchanged. Set `privatePreview: true` on a new plan to keep the Harbor password. Existing sites and saved drafts retain their access settings.

Use `plan_project_configuration` while restricted with `group` set to `mail` for SMTP, `identity` for application and sender names and sender address, or `mirror` for a mounted backup destination. Only the chosen group changes. Omitting the group keeps the full manual update flow.

### Manual setup

Enter SMTP and application settings only in Harbor's native dialogs. For a private preview, save the preview password in your password manager and use the username **preview** over HTTPS. Applications declaring INVOICE_BACKUP_PASSWORD in config/filesystems.php require the independently retained encryption password and a writable mounted mirror directory with an empty .easyinvoice-backup-volume marker. Provision the mount separately. A mounted directory alone cannot prove off-site replication.

Use **Production access** on the project or `get_launch_readiness` to check the revision, authenticated application, anonymous denial, HTTPS, worker, scheduler and Redis persistence. A private route intentionally returns HTTP 401. A declared Laravel /up endpoint can serve the release check while the homepage redirects to a same-site editor. Inspect configured names using `get_project_configuration_status`. Use `plan_project_configuration` while restricted to replace private values, refresh cached configuration and restart workers. Keep the existing backup password.

Test registration and queued mail, guest invoices, PDF access from a second browser, and recovery from an independently retained backup. Confirm operator and privacy disclosures. Review `plan_launch` and approve on the Mac only after those checks pass. Harbor verifies the route after opening access and restores preview protection on a failed check. Verify the actual result with fresh inventory and `verify_project`. Use `plan_restrict_access` to restore password protection. An interrupted launch requires a fresh inspection.

### Disposable verification

Run `bash scripts/acceptance.sh ubuntu-26.04` for the existing-host probe, PHP-FPM installation and startup, dedicated Redis persistence and preview authentication. Run `bash scripts/invoice-lab.sh /absolute/path/to/easyinvoice` with the original EasyInvoice v1 checkout on an ARM64 Mac for the PHP 8.5 release. The default fixture verifies Mailpit, a local encrypted backup and an identity-only update. Set `HARBOR_INVOICE_CAPTURE=0` for the manual SMTP, mirrored backup and launch fixture. Both use a local Git bundle, synthetic secrets and an isolated test certificate. Real DNS, provider deploy-key registration, public certificate issuance and an off-site restore remain owner checks.
