# SSH hosting release checks

Local candidate testing on Apple Silicon, 14 December 2026. Production distribution remains on hold. Harbor accepts SSH access to a VPS supplied by its owner. No provider credentials are needed.

## Repeat the checks

Use a dedicated Mac login without production credentials. Install the Go toolchain from go.mod, Node 24, Python 3, Xcode command line tools and Lima. Encrypted restore rehearsals need local MySQL 8 and PostgreSQL binaries. The disposable acceptance scripts create private temporary Lima and Harbor directories. They run system package changes, reboots, application deployments and deletions only inside the test guests. Keep real SSH keys, repositories, application secrets and customer domains out of these fixtures.

| Command | Coverage |
| --- | --- |
| `npm ci && bash scripts/verify.sh` | Go tests and vet, shell syntax, Python parsing and tests, frontend types, formatting and compilation, packaged native launch |
| `bash scripts/acceptance.sh app` | Three disposable VMs, native authentication, deployment families, failure recovery, Codex deployment and rollback, encrypted restore rehearsals |
| `bash scripts/acceptance.sh bootstrap` | Minimal Debian 12 guest without Python or sudo, root bootstrap, replacement login, reboot and independent readiness |
| `bash scripts/acceptance.sh codex` | Server and software review, native approval protocol using an isolated test responder, replay rejection and operation history |
| `bash scripts/acceptance.sh ubuntu-24.04` | Root bootstrap, real Laravel 12, SQL, mail, search, redeployment, failed build, rollback, retirement and reboot |
| `bash scripts/acceptance.sh ubuntu-22.04` | Base packages, version-specific PHP, Node, database, Redis, services and release lifecycle |
| `bash scripts/acceptance.sh debian-12` and `bash scripts/acceptance.sh debian-13` | Debian equivalents with distribution PHP and MariaDB |
| `bash scripts/acceptance.sh amd64` | Four checksum-pinned x86-64 cloud images under QEMU in a disposable Linux guest |
| `bash scripts/acceptance.sh all` | Combined lab suite |
| `bash scripts/candidate.sh` | Clean export of HEAD, fresh dependencies, local ad hoc disk images, mounted copy, two lab launches per app and checksums |

The GitHub workflow runs general checks on pushes and pull requests. The larger suite is opt-in on a dedicated, isolated Apple Silicon runner labelled `harbor-lab`. Set the repository variable `HARBOR_LAB_ENABLED` to `true` only after preparing that runner. Scheduled and manual runs use the default branch. The workflow never publishes an installer.

## Verification record

- **M1**. Deployment blockers and database recovery tests passed. Encrypted restore rehearsals covered MySQL, PostgreSQL and static data, including partial migrations and the legacy migration ledger. A production database switch remains untested.
- **M2**. Real SSH on ARM64 Ubuntu 24.04 and minimal Debian 12 passed administrator replacement, reviewed updates, replay rejection, reboot and independent service verification. The stripped Debian fixture supplies its own DHCP configuration because removing Python also removes netplan. This is confined to the lab.
- **M3**. Runtime resolution, compatibility rejection and installation were tested against distribution PHP packages. An unpacked, unconfigured dpkg fixture blocked Redis setup until explicit repair, then a new review succeeded without installing Redis. A real PHP 8.2 FPM pool extracted from signed Bookworm packages on Debian 13 retained its PID and socket while the new PHP 8.4 FPM pool started on its own socket. Node constraints and npm pins were checked against the verified Node 22 and 24 bundles.
- **M4**. ARM64 Ubuntu 22.04 and 24.04 and Debian 12 and 13 passed application lifecycle tests. Two Laravel 12 sites rejected cross-database reads. Search results and captured mail survived rollback. Retiring one site preserved the other site’s release, database row, inbox and index. Credential isolation, worker and scheduler setup, failed deployments and occupied-host refusal were exercised. Tests used a nested local SSH remote with read-only access.
- **M5**. The packaged WebKit workflow traversed the six-step website wizard with a nested GitLab origin. It checked the production service restrictions, staging defaults, search opt-in, database and TLS review without submitting changes. Separate tests exercised native administrator unlock, credential expiry, command palette, light and dark contrast and the narrow window.
- **M6**. A disposable MCP session deployed and rolled back a static application. A second Ubuntu 24.04 guest passed Codex approval, execution and replay rejection for package refresh, base setup and isolated Go installation. Server readiness tests reject stale or absent evidence. The test approval responder runs only against isolated fixtures.
- **M7**. The clean export passed Go tests and vet, TypeScript, Vite Plus, 41 operations tests, four service tests and an ad hoc Mac build. The prior 18-migration SQLite schema upgraded and reopened with its server record and key intact. Individual scripts were run locally. A hosted CI run remains unverified.
- **M8**. Both editions can be copied out of a read-only disk image and launched in lab mode. Ad hoc signatures and SHA-256 checksums provide local build evidence only.

## Gates before distribution

1. Run the full suite on the exact release revision. Resolve any remaining architecture, upgrade and recovery gaps. Keep the original application available during any deployment or recovery exercise.
2. Use dedicated private GitHub and nested GitLab test projects with read-only deploy keys. Verify host identity, branch drift refusal, deployment, rollback and key retirement. Test self-hosted GitLab separately.
3. Use a disposable public domain and test VPS for DNS, public HTTPS issuance, renewal and independent verification. Check the provider firewall and emergency console before access changes. Confirm existing production behavior with an authorized pilot.
4. Sign the release with a valid Developer ID Application identity, notarize and staple the distribution, verify Gatekeeper on a clean Mac and test the actual release upgrade with synthetic data. Ad hoc builds stay local. Keep signing credentials outside source control and automation logs.
5. Record the approved commit, version, release notes, checksums and rollback procedure before tagging or publishing. Keep the prior app and a matching pre-upgrade profile backup. Restore a profile only with Harbor closed. App rollback does not undo remote changes.
