# Harbor

Harbor is a single-user macOS app for managing Ubuntu and Debian servers over SSH. Bring your own VPS.

- [SSH hosting guide](docs/ssh-hosting.md) covers fresh server setup, software review, GitLab and GitHub deployments and Laravel development services.
- [Release checks](docs/ssh-release.md) records disposable acceptance results and remaining distribution gates.
- [Desktop and Codex workflows](docs/harbor-workflows.md) covers daily operations, website setup and operational health.
- [MVP specification](docs/mvp.md) covers product decisions, screens and operating rules.
- [Implementation plan](docs/implementation-plan.md) tracks milestones, dependencies, tests and acceptance evidence.
- [Forge migration checklist](docs/forge-migration.md) covers inventory reconciliation, pilot deployment, recovery and retirement.

Full scans check enabled public domains from the Mac and report response, latency, public certificate expiry and last success. Redirects are recorded without following them. Origin checks use the server’s loopback listener and trust store. A CDN can serve a different certificate. A possible cron match is a clue for review. Certbot actions require a verified Certbot configuration. nginx changes require a visible Linux worker process list so Harbor can verify the reload.

## Use Harbor on macOS

Open `/Applications/Harbor.app`. The **LIVE** badge identifies the workspace for real servers. Select a server, then a project. Harbor reuses the existing profile in `~/Library/Application Support/Harbor`, applies local schema updates and queues a read-only scan at launch. SSH uses the saved connection and your Mac’s OpenSSH configuration. Select **Trust this server** once to let Harbor and connected agents perform server operations, including root commands and deletion, without further approval while this Mac is unlocked. Filtered output is shared automatically. Use **Access** to replace the password or revoke trust. For manual review, leave the server untrusted and choose **Unlock sudo** when needed. Standalone commands authenticate separately.

Build the Apple Silicon app with `bash scripts/desktop.sh --production --dmg`. This creates an ad hoc signed local build in `dist/Harbor.app` and `dist/Harbor.dmg`. If the profile directory is absent, Desktop asks before creating a new one. Quit and restore the old profile if the directory is missing unexpectedly. The app and laboratory share the same interface but keep separate SSH identities, app data and Keychain entries.

Server monitoring runs independently of the desktop. Review seven days of samples, the separate one-hour offline test and scheduled certificate renewals under **Operational health**.

## Run Harbor Dev

The default build remains lab-only. See [laboratory setup and verification](docs/laboratory.md).

Harbor connects to real hosts. The current build supports read-only scans, local adoption, manual releases, recovery, resource operations and project setup. Read the [Ubuntu verification record](docs/verification.md) before relying on a workflow. Forge retirement and cancellation are recorded in server history.

Use the Go version in `go.mod`, a Node version supported by `package.json` and the system OpenSSH client. From the repository root run

```sh
npm ci
npm run package
./dist/harbor-dev serve
```

Open [Harbor on loopback](http://127.0.0.1:8010). Use this exact host. Stop the process with Ctrl+C. The packaged binary includes the frontend and extracts its assets into a temporary directory on launch. After building, you can move the binary outside the checkout. It needs no separate PostgreSQL, Node or queue worker process.

On macOS, the first development launch creates `~/Library/Application Support/Harbor Dev/` with a persistent app key and SQLite database. Migrations run before listening. The starter's `.env.example` is unused. Do not copy it. Use process overrides for an alternate port or isolated profile, for example

```sh
HARBOR_PORT=8010 HARBOR_DATA_DIR="$HOME/.harbor-dev" ./dist/harbor-dev serve
```

An existing override directory must be private (mode 0700). Anyone with access to the local workspace can operate Harbor. Keep it on your own Mac and do not forward its port.

## Connect a server

The following operational notes describe the production edition. In Harbor Dev, use a registered lab alias and the private Lima identity. Never substitute the existing production executable for a development command.

1. Verify the server fingerprint independently and establish trust in OpenSSH first. Harbor refuses unknown or changed host keys.
2. Select **Add server** and enter a name, SSH alias or host, and environment. Leave the port blank for OpenSSH defaults. Set an explicit username if the remote account matches your Mac username, since Harbor uses `forge` when OpenSSH resolves to the local username.
3. Use your SSH agent and config, or specify an absolute or `~/` key path. Load passphrase-protected keys in the agent. Harbor runs noninteractively.
4. Select **Test connection**. Harbor reads Linux identity and OS information and checks whether sudo privileges can be listed noninteractively. Select **Save server** to recheck and persist the connection. Saving queues a read-only inventory. Harbor repeats it on launch. Opening a server refreshes health every 30 seconds while the page is visible.

## Operate a prepared host

Harbor assumes Ubuntu with OpenSSH, Python 3.10 or later at `/usr/bin/python3`, systemd and the Debian nginx layout. For root schedules and database names, select **Unlock sudo** and then **Scan server**. Locked scans mark password-protected checks **Requires sudo** and retain previously verified results. Health polling never uses the unlocked session. The Mac app supports [unlocking sudo once and optionally using Keychain](docs/laboratory.md#unlock-sudo-on-the-mac). Choose **Open in Terminal** to reuse it for reviewed tasks. Without an unlocked desktop session, privileged resource actions rely on `sudo -n`. This requires administrative trust. Review the [embedded remote scripts](actions/remote) before enabling write access. Keep the management account separate from dedicated application accounts where possible. Harbor does not install server dependencies.

Run `./dist/harbor-dev server:audit --server=1` from an interactive terminal with your saved server ID. SSH prompts through remote sudo for a single read-only audit. It checks root schedules, MySQL visibility, nginx and service state. Only recognized audit fields are saved to local Activity. No password or raw terminal transcript is saved. It does not grant the web process administrative access.

For existing release layouts with the same non-root SSH and project account, the reviewed static and PHP asset workflows run as the owner. Exclusive Supervisor processes require separate noninteractive permission for their exact status and restart commands. Harbor checks permissions and worker ownership before activation. Harbor starts a detached process with a one-hour timeout in `~/.local/state/harbor/jobs/<request-id>`. Static releases disallow hooks. PHP builds run as the owner with no new privileges and can access that account’s files. Use only trusted repositories. Harbor checks enabled nginx configuration and service state without reloading it. A host that kills processes on logout may interrupt a job. Resolve an unknown result against the live release before retrying.

1. Start on **Servers** and select a server to see its projects. Use **Overview** in the server sidebar to inspect the latest scan and resolve missing permissions. **Settings** supplies defaults for new SSH connections, PHP and project folders.
2. Choose **Import** in **Projects** to review and adopt a discovered site locally. Check ownership, repository, branch and exclusive nginx and worker links. Use **Review and edit local mapping** to correct an adopted project after a fresh scan. A project with uncertain links needs review. Missing resources retain their last-seen dates and stay separate from actionable inventory. **Remove from Harbor** only removes the local mapping.
3. Select a project to open its overview. Use the project menu for deployments, services, domains, configuration, logs and settings. The breadcrumb returns to the server’s projects. Direct project links still work. Before deploying, verify the host has Git, curl, setpriv, systemd-run and the chosen runtime. Go and Node deployments also require ss (iproute2) and cgroup v2. Harbor checks that each loopback listener belongs to its candidate systemd unit. Check Git host trust as the project user. Review the scripts, health URL and migration compatibility. New adoptions block deployment and rollback until you mark external deployment triggers paused or absent. Verify Forge and CI directly. Disable competing triggers only during an approved cutover. Keep credentials out of commands because scripts are stored locally and on the server.
4. **Deploy** normally stages a transient systemd job under `/var/lib/harbor/jobs/<request-id>`. The controller manages system resources and runs project commands as the project owner. **Activity** shows its result and release paths. If SSH disconnects, reconnect and let Harbor reconcile the existing job. If nginx recovery fails, inspect the active upstream and release link before stopping any retained services. Do not replay an unknown migration. **Roll back** restores application code only.
5. For **New project**, use a fresh account and path below `/var/www/{user}/`. Review the plan before creating anything. Register the displayed public key for read access and establish the Git host's verified SSH key for the new user before continuing. Resume from Projects if interrupted. Laravel setup creates a shared environment and storage. Confirm application-specific database configuration before relying on it. Node and Go need a managed nginx upstream. An existing site without this layout requires separate preparation.
6. Review resource changes carefully. Database passwords are displayed once. New PostgreSQL databases remove default PUBLIC database privileges. Existing databases retain inherited access. Review warnings after revoking direct grants. Environment values travel over SSH on explicit access. Save operations create a remote backup under the project’s private `.harbor-backups` directory. Certificate issuance through the resource panel requires an unambiguous, self-contained HTTP site. Server deletion requires a dedicated Harbor-created project with intact receipts and no TLS or unaccounted dependencies. It archives the project, nginx definition and applicable runtime configuration under `/var/lib/harbor/projects/<plan-id>/retired`. It retains the account, keys and databases. Treat these recovery files as sensitive.
7. Save a private copy of **Download recovery guide** from Operational health. Verify backup coverage, restore access and deployment independence regularly.

## Operational controls

Select **Edit connection** to retest and replace credentials on the same endpoint. **Scan server** refreshes diagnostics, origin certificate evidence, public routes and server backup metadata. Open **Backups** for encrypted copies on this Mac and manual exports. See [local recovery](docs/harbor-workflows.md#local-backups). See [server jobs](ops/README.md) for deployment prerequisites. The 30-second metrics refresh skips public requests. To adopt a batch, review each project, add it to the reviewed list, then confirm local adoption. Batch adoption marks external deployment triggers active. Verify ownership before claiming exclusive resources.

Resolve the intended commit to preview a deployment. Harbor checks the revision again before cloning. A changed branch stops the attempt. Active triggers, destructive reset workflows and in-place layouts require separate resolution. The reset command check catches common Artisan commands and cannot establish the safety of arbitrary shell scripts. Review all scripts and backups independently.

The [standalone jobs](ops/README.md) describe server monitoring and legacy backup recovery. Keep backup timers disabled. Review independent recovery regularly.

## Development

Use `npm run dev` for the Go server and Vite. Use a separate `HARBOR_DATA_DIR` during development. For framework commands use `go run . route:list`, for example. The HTTP tests use isolated SQLite. The SSH integration test uses OpenSSH, ephemeral keys and a loopback test endpoint.

## Verification

```sh
go test ./...
go vet ./...
npm run types:check
npm run check
npm run build
```

See [AGENTS.md](AGENTS.md) for conventions. The stack is Laravel for Go, Inertia, React, TypeScript and Tailwind.

## License

See [LICENSE.md](LICENSE.md).

### Independent operations

Open server **Settings** for the administrator audit. **Security** displays SSH key fingerprints and local firewall visibility. **Maintenance** displays installed tools, restart markers, timer state and the local package index. Review maintenance changes before confirming. **Monitoring** combines the last scan with independent server samples, if configured. **Backups** is deferred. Server-local monitoring operates without it or an external alert service. Save a version in Monitoring and review its installation in Harbor. See the [server job installation and recovery guide](ops/README.md).

Project **Services**, **Scheduler** and **Databases** list resources linked to that project. **Logs** fetches the latest redacted lines on demand and optionally refreshes every ten seconds. Review downloaded excerpts before sharing them.

Open **Operational health** for current checks and server history. Read the [operating guide](ops/README.md) before applying infrastructure changes.

For project-specific GitHub and GitLab deploy keys, scheduler intent and reviewed MySQL account changes, see the [operations guide](ops/README.md) and [verification record](docs/verification.md).
