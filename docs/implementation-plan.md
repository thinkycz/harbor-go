# Harbor implementation plan

**Status · 12 December 2026** — M1 verified locally. M2–M6 have working implementations with partial Ubuntu acceptance. M7 has a private live inventory, a handover export and an offline rehearsal. Production acceptance is open. See the [verification record](verification.md) for specific limits and the next checks. Follow the [MVP specification](mvp.md) for product behavior and the [Forge checklist](forge-migration.md) for live acceptance. Technical defaults below are implementation proposals. Record deviations and supporting evidence here as work proceeds.

Complete each milestone in order. Check off a task when its behavior and tests pass. Under each milestone record the date, revision, checks, redacted evidence and any remaining blockers. Keep live checks separate from local tests. A checklist entry does not authorize a production change.

## Phase one UX priority · Quiet startup and live activity

Address this before adding dashboard alerts. Users should be able to tell what is running, what finished and what needs their attention without dismissing routine updates.

- [x] Keep automatic startup scans in the background. Show a neutral “Checking server…” beside the affected server while it runs, then show the last checked time. Background checks must never open or expand Live activity. Identify automatic work at its source, independent of display text.
- [x] Show only meaningful, currently running operations in Live activity. Use the same filtered list for the count, collapsed summary and expanded panel. Show the current step, elapsed time and relevant controls. Keep step history in Activity. Preserve access to cancellation and any required approval or unlock.
- [x] Remove each finished task on the first update that reports completion, regardless of outcome. Remove the eight-second grace period and persistent finished rows. Close the panel when empty. Reopening Harbor or navigating between pages must not bring back finished tasks.
- [ ] Keep outcomes in Activity. Surface unresolved issues on the dashboard and affected server or website, with a specific explanation and action. For example, “3 checks need administrator access” can link to “Unlock and check again”. Reserve warnings for verified problems. Avoid generic retry instructions after a completed refresh. Make blocked tasks that need input reachable outside Live activity.
- [ ] Verify in the lab with successful, partially restricted and failed startup scans, a manual refresh, concurrent deployments finishing separately, cancellation, blocked access and navigation. Confirm startup stays quiet, counts match running work, no dismissal is needed, and genuine failures and recovery actions remain easy to find. Check light and dark appearances.

## Roadmap verification · 14 December 2026

Working tree based on `eddcf95`. The desktop lab verified a silent startup panel, available unlock controls, separate session and background access, the website wizard, search and both themes. Go lifecycle tests and rendered component checks cover concurrent tasks, completion and cancellation. The full startup matrix above still needs interactive testing.

- [x] Separate redirect confirmation from operational failures in saved inventory, dashboard and MCP results. Keep exact URL expectations and recheck after approval. Legacy hostname-only results with multiple possible URLs require manual selection.
- [x] Register 67 MCP tools, document the [capability map](agent-capabilities.md) and check web write handlers in CI. The disposable Ubuntu MCP test covers regular and administrator command execution, separate denial, reviewed output and provisioning. The app suite also exercises deployment and rollback.
- [x] Run `bash scripts/verify.sh`, `bash scripts/acceptance.sh codex` and `bash scripts/acceptance.sh app`. The disposable app suite passed static, PHP, Go, export and Next.js deployment drills, migration recovery and restore checks. The final local verification also covers changes made during the lab runs.
- [ ] Verify every workflow variant through the packaged bridge and desktop, including complete redirect review and recovery after a disconnected custom command. Route coverage alone cannot prove behavioral parity.
- [x] Check 29 screens at 390 and 1280 pixels in light and dark WebKit, keyboard search and Escape, failure details, a restricted server, and redirect confirmation. Run `node scripts/check-ui.mjs` after packaging with Playwright WebKit installed.
- [x] Exercise all 67 tools through the packaged bridge. The [verification matrix](agent-capabilities.md#daily-use-verification--14-december-2026) separates structured reads, proposals and rejected requests from verified changes. CI requires every registered tool to have a classification.
- [x] Exercise actual loopback TLS, a reviewed monitoring change and fresh redirect verification on Ubuntu, plus loss of a custom command result without replay. Debian 13 passed TLS, deployment, failed build, rollback, retirement of the lab fixture and restart checks.
- [ ] Complete remaining partial or blocked workflows in the matrix and manually review keyboard traversal and VoiceOver across every interaction.

Personal installations use a local ad hoc signature. Developer ID, notarization and public distribution are outside the personal release scope.

The development app uses a separate laboratory profile. No production installation, server configuration change or Forge retirement is part of this verification.

## Engineering baseline

- Start from the existing Go module and Inertia app. Locate matching docs with `.agents/skills/writing-laravel-go-apps/scripts/docs-path.sh`. At planning time the framework is v0.2.0. Read the relevant guides and project skills before each slice.
- Register routes in `routes/web.go`, wire services through `services.New` and `services.From`, register migrations in `database/migrations/migrations.go` and options in `bootstrap/app.go`. Use resource handlers, typed validated inputs, direct domain actions and Inertia pages under `resources/js/pages`. Keep remote execution out of HTTP handlers.
- Use durable local IDs. Scope every lookup to its server and validate linked project ownership. Keep observed resources separate from adopted mappings. Store timestamps in UTC and display local times. Exclude credentials, environment contents and unredacted command output from fixtures and history.
- Use `tests.New(t)` for HTTP tests, direct tests for parsers and runners, and a disposable Ubuntu host for real operations. Include PHP, Go, Node and static sample projects with known health endpoints. Run destructive and failure drills there. Never point automated tests at the live server.
- Run the following from the repository root at every milestone that changes code. Install frontend dependencies with `npm ci` on a fresh checkout. Run focused tests during each task. Check the affected flows in a browser at desktop, tablet and mobile widths.

```sh
go test ./...
go vet ./...
npm run types:check
npm run check
npm run build
```

## M1 — Start Harbor locally and connect to a server

**Input** — Current PostgreSQL account starter. **Exit** — Launch a packaged panel on a clean Mac user profile, test SSH and reopen a saved connection without running PostgreSQL, Vite or a separate local worker.

- [x] **M1.1 Replace starter persistence.** Register `sqlite.Driver` in place of PostgreSQL. Document built-in configuration in the README and update test setup, migrations, demo seeding and dev scripts. The starter environment template is unused. Use a private writable app data directory outside the checkout for SQLite and a persistent app key. Initialize a fresh database on first launch, detect migration failure and leave existing PostgreSQL data untouched. Test fresh start and restart with a file-backed database in addition to isolated framework tests.
- [x] **M1.2 Establish local access.** Remove starter auth pages, account routes, user-dependent shared props, verification mail and obsolete tests. Keep sessions for CSRF. Bind only to IPv4 loopback, restrict Host to the configured local host and port, reject foreign origins on writes and disallow cross-origin reads. Cover invalid host, cross-site requests, missing CSRF, unavailable account routes, direct dashboard access, `/up` and `/api/version`.
- [x] **M1.3 Deliver the shell.** Replace the account layout with shared navigation, compact headers, tables, badges, dialogs, loading and error states. Render the empty dashboard, Servers list and SSH defaults. Preserve the existing translation mechanism independently of user accounts. Add navigation destinations as their pages become functional.
- [x] **M1.4 Connect over SSH.** Persist servers with name, alias/host, optional port/user overrides, environment, key path reference and last connection result. Use system OpenSSH in noninteractive mode with timeouts, argument boundaries, validated destinations and host key checking. Honor alias settings before applying default user `forge` and port 22. Offer an explicit file fallback after authentication failure. Never retry a host identity failure with another key.
- [x] **M1.5 Test and save.** Add `POST /server-connection-tests`, `POST /servers` and `GET /servers`. Check identity, OS and available privileges without installing or modifying anything. Report unknown or changed host key, missing agent, denied access and timeout separately. Test alias resolution, path handling, rejected option-like inputs and absence of key contents in responses.
- [x] **M1.6 Package.** Build frontend assets before compiling Harbor. Include the Vite manifest and assets alongside the existing embedded views in the distribution. Verify `harbor serve` from outside the checkout with no dev server, second launch persistence and loopback-only listening. Document installation and data location.

**Evidence** — Packaged launch transcript, browser smoke check, SQLite restart and redacted SSH test against the disposable host.

### Local verification · 2026-12-12

Working tree based on `0ded319`. All five engineering checks passed, including a clean frontend build through `npm run package`. The packaged binary ran from outside the checkout with a fresh data directory. The listener was restricted to `127.0.0.1` and an unexpected Host returned 403. Browser checks covered the empty dashboard, connection dialog, failed local SSH test and Servers navigation at desktop, tablet and phone widths.

- `TestLocalRestart` reopens a file-backed SQLite profile and verifies the server record and app key. HTTP tests cover account route removal, request protections, failed and successful probes, duplicate names and rejected SSH input.
- `TestOpenSSHConnection` runs the system client against a disposable loopback SSH endpoint with a test agent, file key, alias and verified host key. The endpoint checks the requested command and returns fixture output. It does not execute a Linux shell.
- Subsequent Ubuntu checks exercised the saved connection and a limited account. The OpenSSH integration test also rejects a changed key and reports a stalled connection. See [access and discovery](verification.md#m1-and-m2--access-and-discovery).

## M2 — Discover an existing server without changing it

[Verification and open checks · M2](verification.md#m1-and-m2--access-and-discovery)

**Requires M1.** Deliver dashboard, server detail, discovered projects and operation history. This is the first live read-only acceptance point.

- [x] **M2.1 Track operations.** Add operations and ordered steps with target, kind, timestamps, state, sanitized summary and bounded log excerpts. Implement `POST /servers/{server}/scans`, `GET /operations` and `GET /operations/{operation}`. Return the operation ID promptly. Coalesce duplicate scans per server. Mark interrupted local scans incomplete and allow a fresh scan.
- [x] **M2.2 Collect evidence.** Implement separate read-only collectors for OS, host health, runtimes, nginx, release paths, Git metadata, certificates and renewal owners, Supervisor, systemd, crontabs and MySQL/PostgreSQL catalogs. Capture per-collector availability, time and failure reason. Strip credentials from remote URLs. Never execute discovered project scripts or read environment values during a scan.
- [x] **M2.3 Reconcile.** Persist scan runs and observations keyed by server, resource kind and native identifier. Correlate domain, web root, resolved release, working directory and process owner. Mark uncertain matches for review. Retain the last successful data for failed collectors and distinguish stale, missing and inaccessible results. Repeated scans must not duplicate rows or overwrite adopted settings.
- [x] **M2.4 Present health.** Start one scan per registered server per app launch. Add manual rescan and lightweight 30-second refresh only while the detail page is visible. Stop polling on exit. Aggregate attention items with links and timestamps. Use 30 days as the proposed certificate warning threshold. Test unavailable servers, partial results and recovery.
- [ ] **M2.5 Verify discovery.** Use sanitized fixtures covering symlinks, multiple domains, shared services, missing binaries and permission errors. Compare disposable-host configuration before and after scanning. Then reconcile the approved live scan using the [inventory baseline](forge-migration.md#inventory-baseline).

**Evidence** — Collector coverage, repeat-scan comparison, before/after configuration comparison and explanations for every live inventory discrepancy. Keep unresolved live checks open.

## M3 — Adopt a project without changing its runtime

[Verification and open checks · M3](verification.md#m3--adoption)

**Requires M2.** An operator can review and adopt a discovered project, inspect logs, then remove its local mapping without affecting traffic.

- [x] **M3.1 Review associations.** Show candidate type, owner, root, current target, repository, branch, runtime, shared paths, linked resources and unresolved fields. Allow corrections. Preview differences between the detected setup and Harbor defaults. Record whether each linked resource is exclusive, shared or uncertain.
- [x] **M3.2 Persist adoption.** Add projects and resource links. Implement `POST /project-adoptions`, `GET /projects`, `GET /projects/{project}` and local-only `DELETE /projects/{project}`. Prevent duplicate adoption by canonical server/root. Preserve orphaned history with a safe target label. A stale scan requires review before adoption.
- [x] **M3.3 Inspect readiness.** Verify Git read access, dependency versions, permissions, release structure, migration expectations, nginx linkage, worker ownership and health URL. Show blocking discrepancies, including Forge-only macros and existing auto-deploy triggers. Never silently take control or create files during adoption.
- [x] **M3.4 Add logs.** Offer bounded, redacted reads of linked application and process logs. Reject arbitrary paths and unrelated server IDs. Test unreadable logs, ambiguous matches, unsupported frameworks, changed symlink targets and remove/re-adopt.

**Evidence** — One reversible adoption on a disposable host, preserved ownership and configuration, and a reviewed pilot mapping with no remote changes.

## M4 — Deploy manually and recover independently of the Mac

[Verification and open checks · M4](verification.md#m4--manual-deployments)

**Requires M3.** Start with a Laravel PHP vertical slice, then verify every supported runtime. Use an existing deployable fixture for each type before new-site provisioning exists.

- [x] **M4.1 Persist an attempt before dispatch.** Add deployment and release records tied to operations, including unique request ID, revision, previous target, candidate target, stage, timestamps and recovery outcome. Expose `POST /projects/{project}/deployments` and `POST /projects/{project}/rollbacks`. Reject conflicting actions. Snapshot the reviewed script version and configuration references.
- [x] **M4.2 Run detached.** On explicit deployment, stage a versioned runner and private per-operation files outside the public root. Launch via a transient systemd unit under the intended user after checking permissions. Acquire a server-side project lock and write atomic stage/result records and bounded sanitized logs. Block dispatch if prerequisites are missing. No permanent daemon.
- [x] **M4.3 Reconnect.** Poll by operation ID and log offset while active and reconcile unfinished records on startup. If dispatch acknowledgement is lost, inspect the remote record and unit before any retry. Never infer failure from disconnection or rerun a migration blindly. Show unknown outcomes and require review when evidence is missing.
- [x] **M4.4 Build the first release.** Validate Git access and disk space, resolve the requested branch to a commit, prepare an isolated release and link shared paths. Provide editable build, migration and post-deploy sections. Translate the pilot's Forge macros into managed steps. Run project commands without management privileges. Stop on nonzero exits.
- [x] **M4.5 Activate safely.** Implement atomic PHP/static symlink swaps and Go/Node candidate instances on free loopback ports. Verify candidate readiness where applicable. Serialize shared nginx edits, test config before reload, verify the live route with the intended hostname and refresh linked workers. Keep the previous target available through verification.
- [x] **M4.6 Recover.** Keep the old site active on build or preflight failure. On critical post-activation failure restore the previous target, nginx and workers, then verify health. Report rollback failure separately. Flag attempted migrations for review. Support manual rollback and prune only eligible releases after success.
- [x] **M4.7 Prove continuity.** Exercise all four templates plus Next.js static export. Inject clone, build, migration, health, reload and rollback failures. Disconnect SSH and restart Harbor mid-build. Repeat a request, race two deploys and test retention after seven successes. Observe the public route continuously during cutover.

**Evidence** — Revision and operation history for each type, uninterrupted successful route checks, a single execution across reconnect, rollback results and proof that no database reversal occurred.

**Lab progress** — All four runtimes, Next.js export, proxy port ownership, reload failure, failed recovery and reconnection have [Ubuntu evidence](verification.md#m4--manual-deployments). The translated reference script passed on a disposable PHP site. Review the real pilot script and migration compatibility during M7.

## M5 — Operate adopted projects

[Verification and open checks · M5](verification.md#m5--resource-operations)

**Requires M4.** Reuse the operation timeline, locks and recovery behavior. Run each change against a disposable host first.

- [x] **M5.1 Processes.** Add project-scoped start, stop, restart and log actions for Supervisor and systemd. Preview a conversion with owner, working directory, instances, startup policy and command. Back up the old definition, stop the old workers before enabling replacements and restore the old manager on failure. Verify no duplicate consumers and correct restart after reboot.
- [x] **M5.2 Cron.** Add owner-aware CRUD and disable controls, PHP and Go presets, preview and revision checks. Test unrelated comments, environment lines, nonstandard schedules, conflicting edits and duplicate prevention.
- [x] **M5.3 nginx.** Show config and linked domains. Stage changes, back up affected files and links, test the full configuration, reload and verify health. Restore on failure. Test invalid config, concurrent edits and shared sites.
- [x] **M5.4 TLS.** Check DNS, HTTP challenge reachability, current certificate bindings and renewal ownership. Support Certbot issue, renew and separately confirmed deletion. Verify unattended renewal and nginx reload with Harbor closed. Test multi-domain validation, failure and refusal to delete a bound certificate.
- [x] **M5.5 Environment.** Serve full text on explicit request through a non-cacheable endpoint outside Inertia history. Save with a revision check and private remote backup, preserving owner, mode and shared symlink. Exclude payloads from flash, diagnostics and logs. Test stale edits, multiline values, interrupted writes and recovery.
- [x] **M5.6 Deletion.** Separate server deletion from M3's local removal using `POST /projects/{project}/deletions`. Recompute the reviewed plan immediately before execution, verify typed name, reject shared or uncertain ownership and retain databases. Report partial completion. Test mismatched names, target changes and duplicate submissions.

**Evidence** — Redacted before/after inventory for each resource, failure and recovery results, and a search for a synthetic secret across logs, history and SQLite.

## M6 — Create a project on a prepared server

[Verification and open checks · M6](verification.md#m6--provisioning)

**Requires M5.** Fresh machines and dependency installation remain out of scope.

- [x] **M6.1 Database operations.** Implement engine-specific discovery, database/user creation, grants and generated credentials with one-time display or direct project configuration. Verify effective access. Put database deletion behind an independent resource-specific confirmation. Test name collisions, restricted grants and existing data preservation on both engines.
- [x] **M6.2 Wizard.** Implement the [four-step flow](mvp.md#adoption-and-provisioning) with type-specific options, default paths and PHP settings. Preview collisions, existing owners, missing software, ports, domain constraints and privilege requirements. Revalidate on submission.
- [x] **M6.3 Prepare Git access.** On approval create the isolated Linux user, directories and per-project key. Pause for public key registration, verify repository access and resume by operation ID. Never regenerate keys or reclaim an existing directory on retry.
- [x] **M6.4 Provision and deploy.** Record completed resources, configure environment and optional database, prepare the release and challenge-capable nginx site, obtain requested TLS, activate the first release and start applicable workers and schedules. Reuse M4 and M5 actions. On failure expose completed steps and safe resume or reviewed cleanup, preserving pre-existing resources.
- [x] **M6.5 Verify end to end.** Provision each supported type, including static export and multiple Node instances. Test failed Git authorization, missing tools, port conflict, failed certificate issuance and first deploy failure. Repeat after interruption and verify one resource of each requested kind.

**Evidence** — Working URLs on the test host, isolated owners, successful second deployments and idempotent resume results.

**Lab progress** — Dedicated Git SSH keys, Laravel PHP, Laravel Go, Next.js and static provisioning passed on Ubuntu. Account creation recovered after interruption. A staged site resumed after an ACME failure and served trusted HTTPS using a private test CA. Native MySQL access isolation passed with both grant modes. See [provisioning evidence](verification.md#m6--provisioning) for remaining coverage.

## M7 — Demonstrate Forge independence

[Verification and open checks · M7](verification.md#m7--handover)

**Requires M1–M6.** Follow the [live migration checklist](forge-migration.md) one project at a time.

- [ ] **M7.1** Reconcile the current inventory, including workloads outside Forge, and record a disposition for every site, worker, scheduler, renewal, repository credential and external trigger.
- [ ] **M7.2** Verify independent administrative access and recovery. Obtain approval for a pilot and coordinate a single deployment authority. Run a manual deploy and confirm health, revision, worker processing, scheduling and logs.
- [ ] **M7.3** Repeat for remaining workloads. Verify continuity with Harbor closed, review renewal evidence and resolve any dependencies on Forge scripts, credentials, DNS, backups or monitoring.
- [ ] **M7.4** Record go/no-go, unresolved exceptions and recovery instructions. Keep Forge available until all required checks pass. Subscription cancellation and credential revocation are separate operator decisions.

**Current decision · NO-GO** — All ten sites still have Forge push-to-deploy enabled. Root schedules, database access, independent recovery, Git credentials and renewal ownership need further verification. No site has switched deployment authority. See the [handover evidence](verification.md#m7--handover).

**Evidence** — Private completed checklist for each workload, dated verification results and explicit operator sign-off. Never commit production secrets, raw logs or private inventory to this repository.

## Production readiness · 13 December 2026

The [verification record](verification.md) separates local work, disposable-host rehearsals and remaining production gates. The [handover checklist](forge-migration.md) still governs live actions.

### M8 — Access and diagnostics

- [x] Retest and update credentials on a saved SSH endpoint, reject failed probes and prevent reassignment to a different host or port.
- [x] Check management access, root cron, database engines and scheduled jobs. Show remediation, public response, latency, expiry and last success on full scans.
- [x] Distinguish an absent local PostgreSQL installation, a password-gated MySQL catalog, and origin versus public TLS.
- [ ] Verify independent administrator and provider recovery access. Reconcile root schedules, database grants, intended schema and migration ledger. Verify renewal execution and reloads.

### M9 — Local adoption

- [x] Review all ten mappings, save atomically with active triggers, link configured nginx sites, known workers, schedules and certificate candidates. Display readiness on every project.
- [ ] Resolve uncertain resources and capture independent Git identity, database ownership, backups and recovery evidence for every site.

### M10 — Deployment proof

- [x] Review Forge recipes. Preserve the observed PHP build order, offer release-only static activation, flag legacy in-place sites and block destructive workflows. Resolve and pin a reviewed revision.
- [x] Deploy and roll back the two actual pilot revisions on an isolated Ubuntu host. Verify routes and assets after stopping the panel.
- [x] Rehearse PHP 8.4 with a restored database. Pause competing push triggers and deploy the reviewed static and PHP pilot commits. Verify assets with Harbor stopped.
- [ ] Complete remaining eligible applications individually. Keep reset-based scripts blocked until their replacements are validated. Keep excluded applications outside the cutover.

### M11 — Independent operation

- [x] Implement [offline backup and alert jobs](../ops/README.md). Rehearse restore, alert and recovery on Ubuntu.
- [ ] Verify off-host storage, independent alert delivery, restore, Git access, DNS, production TLS renewal, worker processing, database recovery, scheduling and independent SSH. Preserve Supervisor unless a conversion is independently approved.

### M12 — Retirement

- [x] Export private inventory and recovery guidance with the current NO-GO decision. Review published archive and deletion effects.
- [ ] Complete per-site sign-off, demonstrate seven consecutive days of independent operation, verify recovery and confirm account-specific cancellation effects. Any missed critical check keeps the decision at NO-GO. Cancellation and revocation require separate authorization.

### M13–M16 · Independence follow-up

- [x] M13 · Surface origin validity, cron schedule estimates, deploy-hook success and failure evidence. Exercise renewal and nginx recovery on Ubuntu.
- [ ] Verify production root checks, provider recovery and actual independent renewal for each eligible name.
- [x] M14 · Implement scoped retention, metadata and file restore verification. Test Restic and MySQL recovery on Ubuntu.
- [ ] Enroll production off-host storage, protect independent recovery keys and test alert delivery from an external host.
- [x] M15 · Rehearse and deploy the two scoped database workflows and the worker-heavy application. Verify schedules and Supervisor state.
- [ ] Replace the provider-hosted domain after verifying ownership of a replacement and migrating dependent clients.
- [ ] M16 · Establish independent Git key ownership, verify production recovery, account for excluded dependencies and observe seven uninterrupted days. Keep retirement blocked.

### M24–M30 · Current scope

This phase defers backups and external alerts. Keep the existing SSH account and use interactive sudo. The in-place application is in scope with a separate production window.

- [x] M24 · Persist scoped, allowlisted administrator checks. Distinguish empty root cron from an access failure. Provide fixed interactive service commands.
- [ ] M24 · Verify an independent provider recovery session and reconcile the SSH and Git identities before revoking any access.
- [x] M25 · Show renewal ownership, preview an exact nginx binding change and verify origin activation and rollback on a disposable host.
- [ ] M25 · Prove HTTP validation, live issuance, unattended renewal and reload per approved site. Review private origin certificates separately. Archive only confirmed obsolete schedules with explicit approval.
- [x] M26 · Implement versioned local monitoring, on-server timers, incident history, resource samples and a separately enabled observation period.
- [ ] M27 · Prepare the replacement hostname and nginx routing. Prove DNS control, client compatibility and certificate coverage. Retain the old address through the transition.
- [x] M28 · Select a successful revision and recover prior scripts for review. Keep deployment and migration checks in place.
- [ ] M28 · Complete remaining service editing and administrative workflows. Keep privileged changes separate from inventory.
- [x] M29 · Exercise a parallel layout, shared storage, activation and switchback on an isolated guest with synthetic data.
- [ ] M29 · Review production data paths, application integrations and release ownership before a separate cutover window. Preserve the existing checkout for rollback.
- [ ] M30 · Verify all application and service handovers, record seven consecutive days, update the private recovery guide and decide whether to disconnect. Never cancel automatically.

### M31–M38 · Retirement gates

- [x] M31 · Compare Forge and server inventory, check repository access, distinguish interactive administration and prepare reversible retirement of the obsolete schedule.
- [ ] M31 · Apply the grouped preparation after interactive authorization. Prove provider console recovery and replace any dependence on Forge-managed Git credentials.
- [x] M32 · Add reviewed Terminal controls for Supervisor, managed Laravel schedules, package upgrades, selected service restarts, local database access, web firewall rules, PHP pools and renewal checks. Record outcome in Activity.
- [ ] M32 · Finish administration beyond the scoped commands, including general nginx and redirect changes, SSH key management, unmanaged worker edits and certificate recovery from the UI.
- [x] M33 · Rehearse parallel HTTP validation, HTTPS routing, public pages, protected redirects and rollback with synthetic data.
- [ ] M33 · Prepare production routing, verify authoritative DNS, issue TLS, migrate clients, confirm the new application URL, pause external deployments and deploy through Harbor.
- [x] M34 · Rehearse parallel PHP-FPM releases and nginx switchback. Prepare private cutover and recovery commands.
- [ ] M34 · Obtain a separate window, verify scheduled business work and integrations, switch traffic and record a verified Harbor release.
- [ ] M35 · Verify controlled worker outcomes, scheduler completion, database scope, provider recovery and continued offline operation on the final configuration.
- [x] M36 · Distinguish service-timer replacements from manual operations and require current evidence for every hostname.
- [ ] M36 · Install the evidence hook and wait for each real scheduled production rotation.
- [x] M37 · Detect configuration drift, failed checks and sample gaps. Validate coverage and gate observation on handover evidence.
- [ ] M37 · Enable observation after handover and prove 168 continuous hours.
- [x] M38 · Export a private checklist including the calculated decision and scoped evidence references.
- [ ] M38 · Recheck account effects at sign-off. Separately authorize each change to Forge access, credentials or subscription.

## M39–M46 · Remaining handover gates

- Isolate existing MySQL schemas one application at a time. Review the current and fallback releases and their shared configuration first. Confirm the application owner, expected schema, worker links and smoke test. Require a verified server receipt and fresh inventory after each switch.
- Verify repository reads from the deployment account. Compare an isolated fetch of each branch to the reviewed revision. Keep owner-controlled keys read-only and preserve the original credentials until separate authorization.
- Record intended scheduler state per release. Dormant testing schedules stay disabled. Verify active processing separately from the existence of cron definitions.
- Rehearse the in-place storefront with isolated data and a parallel layout. Require a separate production window, drift checks and an independently executable recovery command.
- Resolve provider recovery, old hostname clients, external triggers and service dependencies before starting observation. Require 168 healthy hours with Harbor offline and a genuine automatic rotation served for every managed certificate. Refresh the private recovery guide and export before deciding on retirement.

Backups remain deferred. No readiness result authorizes disconnection, credential removal or billing changes.

## M47–M52 · Isolated development

See [laboratory setup and verification](laboratory.md). All checks here refer to development builds. A successful lab run grants no production authorization.

| Milestone | Implemented | Further acceptance work |
| --- | --- | --- |
| M47 | Server-scoped search and pins, theme controls, sorting, health filters, contextual activity, retained chart windows | Exercise every view with large inventories and long sample histories |
| M48 | Script versions, comparison, expiring previews, explicit migration review, rollback target checks, release inventory and filtered logs | Rehearse PHP 8.4, Laravel Go and Node releases. Review retention and disk use before any pruning |
| M49 | Server and project task selection, single-use Terminal tickets, scoped SSH session, optional Keychain, restricted scheduling and static website lifecycle rehearsal | Exercise remaining runtime and database changes. Package manager and standalone CLI operations still require separate authentication |
| M50 | Apple Silicon development bundle and DMG with private launch authentication, optional menu bar, file panels and secure sudo entry | Verify interactive Mac authentication, downloads, relaunch and crash recovery on the target Mac. Production distribution remains frozen |
| M51 | Disposable SSH and HTTP tests, real static deployment and recovery, standalone sample and renewal evidence checking | Obtain genuine production observations independently. No lab test counts toward the wait |
| M52 | Scoped observation import, rotation gates including aliases, private report checksum, separate approval checklist | Review live inventory, account terms, billing and recovery after both gates. Require separate approval for each external action |
