# Forge migration checklist (historical)

The owner confirmed Forge retirement and cancellation. Prior decisions below describe the migration period. Use [Operational health](harbor-workflows.md#operational-health) for ongoing verification.

Use this alongside the [implementation plan](implementation-plan.md). Copy the per-project checklist into a private operator record for each site. Record dates, revisions, redacted results and exceptions there. An approved read-only scan ran on 12 December 2026. See the [verification record](verification.md) for remaining discrepancies. No deployment, cutover or cancellation took place.

On a server detail page, use **Download handover checklist** to save a private text copy populated from the latest local observations and deployment history. Review stale or unavailable collectors before relying on counts. Fill in the resource owner, disposition, evidence, recovery instructions, date and decision outside this repo. The export never changes the server or Forge.

## Inventory baseline

The Forge UI inspected on 12 December 2026 showed the following. These are comparison points for M2, not a live SSH inventory or a list of resources Harbor may change.

| Observed in Forge | Verify independently |
| --- | --- |
| One connected Ubuntu 26.04 application server with PHP 8.4 and 10 sites | Confirm host identity, architecture, disk space, runtime versions and all active nginx roots, aliases and domains. Explain retired sites, duplicates and extra sites. |
| Three background processes | Two Laravel workers on the most recently deployed site, one for an assistant queue and one using Redis. Another site has a database queue worker. Verify manager, owner, instances, queue options and restart behavior. |
| Four scheduled jobs | Two per-minute Laravel schedulers, weekly package cleanup and a Composer update on a custom schedule. Forge lists both maintenance jobs under root. SSH confirmed only the two Laravel schedules. Preserve user, schedule and working directory. Check for additional cron entries and timers. |
| Several databases listed | Establish actual engines, users, grants, application dependencies and recovery arrangements. The overview alone did not establish the full inventory. |
| Push-to-deploy enabled on all ten sites | Retain Forge control. Check for additional CI and webhooks before scheduling a pilot. Record the verified trigger state in the local mapping. |
| Recent Laravel site using the `forge` account, PHP 8.4 and push-to-deploy on `main` | Candidate reference project only. Verify the actual checkout, shared paths, remote credentials, nginx target and external triggers. Choose a low-risk first pilot with the operator. |
| Active Let's Encrypt certificate on that site, displayed as expiring in about one month | Check exact expiry, names, live certificate, issuing client, renewal schedule and reload mechanism. Determine this independently for every domain. |

The reference deployment created a release, entered its directory, installed optimized production Composer dependencies, ran `npm ci` with an install fallback, built the frontend, optimized Laravel, linked storage, ran forced migrations, activated the release and restarted queues. Preserve intended behavior when reviewing the template. Confirm the need for the install fallback. Replace Forge-specific release and restart macros with independently verified Harbor actions.

## First live scan · M2

- [ ] Confirm the target and SSH host fingerprint through a trusted channel. Confirm the `forge` account and available access. Keep an independent administrative recovery path.
- [x] Run only the reviewed read-only collectors. Do not install tools, execute repository code, change permissions, stage deployment files, issue certificates or restart anything.
- [ ] Compare observed resources against the table. A denied collector means unknown coverage. Resolve or document every discrepancy before relying on its results.
- [ ] Repeat the scan. Verify stable identities, no duplicate projects and no changes to application files, deployment links, services, crontabs or certificates.
- [ ] Confirm that loss of SSH leaves the last successful inventory visible with an accurate timestamp.

## Per-project handover · M3–M7

**Private record** — Project identifier, owner, domains, approved window, current revision, previous release, health URL and expected result, recovery contact, verification date and outcome.

### Review before changing anything

- [ ] Adopt locally. Confirm project root, user, repository, branch, runtime, release layout, shared environment and storage, processes, cron jobs, database links and certificate ownership.
- [ ] Compare the actual Forge script with Harbor's reviewed commands. Verify Git access without relying on a Forge-managed credential that may disappear. Confirm required privileges and dependencies.
- [ ] Check a usable backup and recovery path for application data and configuration. Verify migration compatibility with the old release. Defer incompatible migrations until a separate recovery plan exists.
- [ ] Rehearse deploy, reconnect and rollback on a disposable equivalent. Record existing nginx and process configuration, the live target and how to restore traffic independently.
- [ ] Identify push hooks, CI jobs, manual deploys and scheduled tasks that could compete. Obtain explicit approval before a live change. Pause competing deployment triggers for the handover and record how to restore them. Keep normal application schedules running.

### Verify the switch

- [ ] Confirm no competing operation is running. Deploy the approved revision manually through Harbor. Record the operation ID, revision, previous target and start time.
- [ ] Check the public HTTPS response and a representative application action, static assets, storage, database connectivity, queue processing and scheduler execution. Verify one active owner for each worker and scheduled job.
- [ ] Confirm the active release matches the intended revision, logs are readable and redacted, and the previous release is retained. Verify the outcome after closing and reopening Harbor.
- [ ] Verify autonomous certificate renewal using the applicable client's safe test mechanism and check the reload path. Preserve the existing renewal arrangement until an approved replacement works. Avoid duplicate renewal jobs.
- [ ] Check the application, workers and scheduled jobs with the Mac offline. Record the next manual deployment procedure and remaining exceptions.

### Stop and recover

- **Unknown result** — Reconnect and inspect the operation ID, remote stage and actual live target. Do not start a second deployment while the first may still be running.
- **Failed activation or health check** — Verify Harbor restored the previous traffic target and workers. If recovery failed, stop further changes and use the recorded independent recovery path. Check live health again.
- **Possible database change** — Inspect migration state and compatibility before retrying or sending traffic to older code. Application rollback does not undo schema or data changes.
- **Unresolved dependency** — Keep Forge available. Restore the previous deployment trigger only after confirming Harbor is idle and the original workflow is safe. Document the blocker before moving on.

## Retirement decision · M7

- [ ] Every site and shared server resource has a recorded disposition, including retired or externally managed workloads. All required sites have verified deployment and recovery evidence.
- [ ] Git access, server administration, DNS, TLS renewal, queue workers, schedules, monitoring and existing backup arrangements have been checked for dependencies on Forge. Resolve gaps or explicitly retain the necessary service.
- [ ] Confirm the provider account and server remain independently accessible. Check current provider and Forge terms and effects before any cancellation. Retain recovery records outside Forge.
- [ ] Record the operator's go/no-go decision. An unresolved critical dependency means keep Forge. Cancellation, deleting servers, changing credentials and revoking access are separate actions outside this checklist.

## Decision record · 13 December 2026

**NO-GO.** Eight push triggers are paused. Eight applications are running Harbor releases. Both reset-based Forge recipes remain unsafe to invoke manually. Their [Harbor replacement](../ops/php-release.sh) passed rehearsal on restored data and live checks. The provider-hosted domain still needs a replacement. The in-place application has passed an isolated rehearsal and requires a separate production window.

Interactive administrator checks and server-local monitoring are available. Confirm provider recovery, independent Git access, independent renewal rehearsals, live certificate coverage, monitoring and worker processing before retirement. See [current criteria](harbor-workflows.md). External notifications and recurring backups are deferred for this phase. A public HTTPS success on a proxied site does not validate its private origin chain. Keep direct certificate verification enabled.

The [Forge server guide](https://laravel.com/forge/docs/servers/the-basics) describes archiving as withdrawing Forge access while retaining the server and provider charges. Check eligibility first. Default server deletion can destroy the provider machine. Do not use deletion as a handover step. The [organization guide](https://laravel.com/forge/docs/organizations) treats plan cancellation separately from organization deletion. Confirm account-specific service end date, data retention and provider billing before any retirement action. No billing or access change is part of this review.
