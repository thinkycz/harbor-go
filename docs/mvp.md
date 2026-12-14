# Harbor MVP specification

Harbor is a local web panel for one developer managing existing Ubuntu servers and client projects. The goal is to operate those projects independently of Laravel Forge, including when the Mac is asleep. The first useful result is a trustworthy inventory. The final result is a verified handover of every workload that still matters.

These are product decisions. The [implementation plan](implementation-plan.md) proposes the engineering steps. The [migration checklist](forge-migration.md) separates observations in Forge from facts still to verify on the server.

## Operating model

| Area | Agreed behavior |
| --- | --- |
| Local application | Laravel for Go, Inertia, React, TypeScript and Tailwind. Launch with `harbor serve` and open the dashboard in a browser. Ship compiled frontend assets with the Go binary. |
| Access | Bind only to `127.0.0.1`. No login, public signup, account management or roles. Keep CSRF, host and origin checks. Anyone who can use the local panel has the operator's authority. |
| Persistence | SQLite stores server connections, project metadata, settings, last observations, deployments and operation history. Remote MySQL and PostgreSQL are managed resources. |
| SSH | Use the Mac's OpenSSH configuration, aliases and agent. Default to the existing `forge` user. Allow an explicit key file path as fallback. Verify host identity and report missing permissions. Never import private key contents into SQLite. |
| Ownership | Discovery reads only. Adoption records a reviewed mapping locally. Preserve paths, users, configuration, working Git access and process managers. Every remote change starts with an explicit operator action. |
| Availability | Builds and deployments run on Ubuntu. Detached operations finish independently of the browser and Mac. Reconnect to retrieve results. No permanent Harbor agent. |
| Health | Scan registered servers on app startup and on demand. Refresh lightweight metrics every 30 seconds while viewing a server. Show last successful observations and their age after disconnect. |
| Deployment | Manual only. Use release directories, health checks, automatic application rollback and five previous successful releases. Never reverse database migrations automatically. |

## Interface and behavior

Use a compact, light, desktop-first admin interface. Keep Harbor branding subtle, use a left sidebar and a small page header with one primary action. Reuse typography, spacing, table controls, labeled status badges, forms, drawers, confirmations and terminal-style log panels. Use status text alongside color. On narrow screens collapse navigation, prioritize identifying columns and keep every action reachable. Avoid marketing elements, nautical decoration and complex infrastructure terminology.

| Screen | Content and actions | Delivery |
| --- | --- | --- |
| Dashboard | Empty state with Add server. Once connected, show online/offline totals, projects, expiring certificates, failed operations, recent deployments and scans. Link each “Needs attention” item to the affected resource. | M1–M5 |
| Servers | Name, host, environment, Ubuntu version, last scan, CPU/RAM/disk, connection status. Add, scan or open. | M1–M2 |
| Add server | Name, SSH alias or host/IP, port, username, development/staging/production, agent or file path. Show connecting, verified success or an actionable error. Test before saving. | M1 |
| Server detail | Health, load average, uptime, last check, projects, processes, nginx sites, certificates, cron, databases and recent operations. Show resource-specific errors separately from reachability. | M2–M6 |
| Projects | Name, type, server, domain, branch, last deploy and status. Distinguish discovered and adopted projects. Review, adopt, open, deploy or view logs as applicable. | M2–M4 |
| Add project | Four-step wizard with a review of actual changes and first deploy. Resume after Git key setup or a failed step. | M6 |
| Project detail | Type, server, domain, repository, branch, path, active release, deployment result/time/log preview, deploy and rollback. Show linked processes, nginx, TLS, environment, logs and deployment settings. | M3–M6 |
| Operations and detail | Filter history by server, project, action and result. Show target, start, duration, step timeline, readable log output and failure summary. Link back to the resource. | M2–M6 |
| Settings | SSH defaults and key references, default project paths and PHP version, confirmation preferences. Required destructive confirmations cannot be disabled. | M1, M5–M6 |

Use “Server scan”, “Last checked”, “Config changed” and “Needs attention”. Show queued, running, success and failed states. If contact is lost, distinguish an unknown outcome from a confirmed failure. Prevent duplicate submissions while work is pending. Surface failed connection tests, scans in progress, deploys in progress, expiring certificates, failed nginx tests and deletion previews. Never show a successful action until the underlying result is verified.

The initial brief mentioned notification email. Delivery and a mail provider were never selected. Use in-app notices for the first release and leave outbound email as a proposed follow-up.

## Adoption and provisioning

Discover nginx sites and domains, project roots and release links, Git remotes and branches, framework and runtime versions, certificates and renewal mechanisms, Supervisor and systemd processes, cron jobs and database names. Distinguish missing, inaccessible and ambiguous resources. Show the evidence behind each proposed association. Require review of uncertain relationships and keep unrecognized projects visible.

For new projects on an existing server, collect the following in order.

1. Choose name, server, type, dedicated Linux user/folder and domain.
2. Enter Git URL, branch and deploy path. Suggest `/var/www/{user}/html` as the configurable project root for new sites. Generate a dedicated deploy key on the server, show only the public key for manual GitHub registration and verify read access before cloning.
3. Choose runtime options below, nginx, TLS and applicable services. Show dependency and permission checks before changes. Explain unavailable options.
4. Review the user, directories, repository, database, processes, domain, certificate and first deployment. Omit disabled steps. Show the plan before creating any resources.

| Type | Runtime and release behavior |
| --- | --- |
| Laravel PHP | Choose PHP version and PHP-FPM, optional MySQL database, worker count and scheduler. Install Composer dependencies, build frontend assets when applicable, run configured Artisan steps and refresh workers. |
| Laravel Go | Build frontend assets when applicable, compile the binary on Ubuntu, run configured migrations and serve through systemd behind nginx. Support workers and scheduler. Default health path is `/up`. |
| Next.js | Choose static export or a systemd-managed Node server with configurable instance count and automatic port allocation. |
| Static site | Build or copy the configured output and serve through nginx. Treat Supabase frontends according to their actual framework and output. |

## Release contract

- Generate editable build, migration and post-deploy commands by type. The operator controls script contents. Harbor controls locking, release creation, checks, activation, rollback and cleanup. Execute project code as the project user.
- Build an isolated release from the selected branch and record the exact revision. Preserve shared storage and environment files. Require compatible schema changes while the previous release is still serving.
- For PHP and static output, atomically switch the live link. For long-running Go and Node apps, start candidates on separate loopback ports, verify readiness, test nginx, switch traffic and drain the old instances. Keep assets and application code on the same release.
- Verify the live route and affected workers. On failure before activation, keep the current release. After activation, automatically restore the previous application, traffic and workers, verify recovery and flag possible database changes. First deployments have no previous release. Report unsuccessful recovery prominently.
- Keep the active release and five previous successful releases. Protect shared files, active operations and pre-existing releases outside Harbor's management. Offer manual rollback to a retained release.

## Resource operations

| Resource | Required controls and limits |
| --- | --- |
| Processes | Show manager, project, state, enabled status, last change and logs. Start, stop and restart. Default new processes to systemd. Offer a reviewed Supervisor-to-systemd conversion with recovery on failure. |
| Cron | Discover, create, edit, disable and delete jobs. Include scheduler presets for both Laravel runtimes. Preserve unrelated entries and owners. |
| nginx | Display domains, enabled state, TLS, config and test result. Enable, disable, test and reload. Block unsafe reloads and restore prior configuration on failed changes. |
| Certificates | Show domains, issuer, expiry, status and renewal ownership. Use Certbot with HTTP validation for single or multiple names and unattended server-side renewal. Issue, renew and delete. Review migration of existing certificates separately. |
| Environment | Fetch the complete `.env` only when explicitly opened. Provide a full text editor, detect concurrent changes, back up remotely and replace atomically with original permissions. Keep values out of persisted local state and logs. |
| Databases | Discover MySQL and PostgreSQL databases, create databases and users, generate passwords and manage grants. Protect existing data. Database removal requires a separate explicit confirmation. |
| Removal | “Remove from Harbor” forgets the local mapping only. “Delete from server” previews exact resources and requires typing the project name. Exclude shared or uncertain resources and preserve databases by default. |

## Deferred

Fresh Ubuntu provisioning, automatic dependency installation, automatic Git deployments, wildcard/DNS validation, database backup and restore management, continuous monitoring and historical charts, a permanent agent, native desktop packaging, teams and public access are outside this MVP. Keep discovery and dependency checks reusable for future provisioning.
