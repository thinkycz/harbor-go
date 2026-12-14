# Harbor SSH hosting preview

This local build is for testing on Apple Silicon Macs running macOS 14 or later. The apps are signed ad hoc for local use and have no Apple notarization. Public VPS and live HTTPS tests were skipped. Use Harbor Dev with a separate lab profile for evaluation.

## What changed

- **Server setup** guides you from a verified SSH connection to an Ubuntu or Debian web server. Bring an empty VPS or connect an existing machine for discovery. Review each privileged change on your Mac. A required reboot gets its own approval.
- **Software** shows installed components, versions, linked websites and readiness checks. Review missing website dependencies when preparing the site. Applications can use versioned PHP pools and isolated Node installations.
- **Add Website** recognizes GitHub and nested GitLab origins. Review the selected revision, runtime requirements and environment. Register only the public deploy key with read access.
- **Development and staging** support dedicated databases, Mailpit and optional Meilisearch for new Laravel PHP websites. Captured mail and search data persist across ordinary deployments and rollbacks. Search indexes are excluded from database backups.
- **Codex** can prepare server, software and website operations and report their status. The owner still approves each operation in Harbor. An expired or rejected ticket requires a new review.
- **Recovery** explains migration blockers and can prepare an isolated empty database for supported, explicitly reviewed Laravel rebuilds. Ordinary rollback keeps database changes.

## Before upgrading

Quit Harbor and back up the complete local profile, including its application key. Keep the prior app available. If an existing installation unexpectedly offers to create a new profile, quit and locate your original profile. To revert locally, quit Harbor and restore the matching app and profile together. Check Activity and remote state before resuming work. Restoring local files does not undo changes made to a VPS.

Use the [hosting guide](ssh-hosting.md) for setup and the [verification record](ssh-release.md) for tested environments and open release checks.
