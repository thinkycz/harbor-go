# SSH hosting release checks

Local candidate testing on Apple Silicon, 14 December 2026. Production distribution remains on hold. Harbor accepts SSH access to a VPS supplied by its owner. No provider credentials are needed.

## Private Mac release

Run `bash scripts/candidate.sh` from the committed revision. Put Lima on PATH and install the matching Playwright WebKit runtime with `node_modules/.bin/playwright-core install webkit` first. The script runs the automated checks, WebKit and the codex and app acceptance suites in a clean checkout before producing ad hoc signed disk images. A completed directory contains BUILD.txt and SHA256SUMS. An output directory alone is not proof of success.

The app suite creates a local Git origin, a managed Mailpit service and a private Pebble certificate authority in a disposable Ubuntu guest. The guest trusts the test CA only within its own OS. The rebuild fixture uses synthetic migration files, real MySQL tables, a small PHP command fixture and a second HTTPS site. It checks rollback, retained data and locked migration accounts. The guest is recreated before password-based tests. Approval responses are simulated in the test binary. Never attach the fixtures to a registered server or a real profile.

For the desktop smoke test, open workspace search with ⌘K, enter a partial destination, move through matches and verify the spoken name and count. Test Escape with a nonempty search and the Close button separately. Review the dashboard in both themes and verify that a redirect with an unconfirmed expectation appears under Requires confirmation. After rollout verify the MCP catalog in a new connection, compare the saved mappings and history against the backup and wait for startup inventory to finish.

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
- **M7**. The clean export passed Go tests and vet, TypeScript, Vite Plus, 41 operations tests, four service tests and an ad hoc Mac build. The prior 18-migration SQLite schema upgraded and reopened with its server record and key intact. A clean export of `41126906450a570170666a551a64040a83fb490f` passed `npm ci`, `bash scripts/verify.sh` and `bash scripts/acceptance.sh all` in sequence on Apple Silicon. The combined run finished on 14 December 2026 and removed the disposable guests. A hosted CI run remains unverified.
- **M8**. Both editions can be copied out of a read-only disk image and launched in lab mode. Ad hoc signatures and SHA-256 checksums provide local build evidence only.

## Disposable guest results

| System | ARM64 on Lima | AMD64 under QEMU | PHP | Managed Node |
| --- | --- | --- | --- | --- |
| Ubuntu 22.04 | Passed | Passed | 8.1 | 22 |
| Ubuntu 24.04 | Passed | Passed | 8.3 | 22 |
| Debian 12 | Passed | Passed | 8.2 | 22 |
| Debian 13 | Passed | Passed | 8.4 | 24 |

Each row covers base provisioning, PHP-FPM, MySQL or MariaDB, Redis, Node, separate Mailpit and Meilisearch instances, rejection of cross-site credentials, a nested SSH remote, redeployment, a failed build, rollback, retirement and refusal of fresh setup on an occupied machine. The full two-site Laravel 12 and Scout exercise used Ubuntu 24.04 ARM64. Other guests used a small PHP fixture. The combined run confirmed occupied-host refusal and cross-site search credential rejection on all eight guests. The Debian 13 AMD64 test booted the kernel and initrd from the verified image directly after the emulated bootloader stalled. It does not establish physical bootloader behavior.

## Local build evidence

The tested app source is `78d0c12d95d38c1774e61e5d8139c478532dcafb`. Later changes cover the emulator, distribution checks and documentation. The disk images were mounted read-only and the apps copied to a temporary Applications directory. Each was launched twice in lab mode and verified again with codesign. No production profile was opened. The following SHA-256 values identify the locally tested disk images. A rebuild may have different checksums.

| Image | SHA-256 |
| --- | --- |
| Harbor-Dev.dmg | `0609ef1734366476d12590ca4f453b9cb1a3480ad87931405c865a25327ec5b4` |
| Harbor.dmg | `fe15cc50344d7e073ca061d6d512feb4f9b07a8a45b04425db42df601b7106b5` |

## Local preview scope

The local preview skips two checks. Neither counts as a pass.

- The eight disposable guests cover SSH provisioning locally. Public VPS networking, public DNS, certificate issuance and renewal remain unverified.
- Both apps use ad hoc signatures for local testing. Developer ID signing, notarization and clean-Mac Gatekeeper acceptance are outside this preview.

Live provider testing remains open. Use dedicated private GitHub and nested GitLab test projects with read-only deploy keys from a local guest. Verify host identity, branch drift refusal, deployment, rollback and key retirement. Test self-hosted GitLab separately.

## Future public distribution only

1. Run the full suite on the exact release revision. Resolve any remaining architecture, upgrade and recovery gaps. Keep the original application available during any deployment or recovery exercise.
2. Confirm the live provider checks above passed.
3. Use a disposable public domain and test VPS for DNS, public HTTPS issuance, renewal and independent verification. Check the provider firewall and emergency console before access changes. Confirm existing production behavior with an authorized pilot.
4. Sign the release with a valid Developer ID Application identity, notarize and staple the distribution, verify Gatekeeper on a clean Mac and test the actual release upgrade with synthetic data. Ad hoc builds stay local. Keep signing credentials outside source control and automation logs.
5. Record the approved commit, version, release notes, checksums and rollback procedure before tagging or publishing. Keep the prior app and a matching pre-upgrade profile backup. Restore a profile only with Harbor closed. App rollback does not undo remote changes.

### Distribution verification

Review the [preview release notes](ssh-release-notes.md) before choosing a release version. On a clean Mac, check the finished, signed and stapled image using the independently approved version and Apple team identifier.

```sh
bash scripts/verify-distribution.sh /path/to/Harbor.dmg "$RELEASE_VERSION" "$APPLE_TEAM_ID"
```

The check verifies the disk image, signatures, team, timestamps, hardened runtime, stapled ticket, Gatekeeper assessment, bundle identity, version and ARM64 executables. It mounts a private copy read-only and prints the SHA-256 digest after checking that the original file still matches. It never launches Harbor or submits the image for notarization. Verify a clean launch and profile upgrade separately.

The local preview image passed disk integrity verification and was rejected by the distribution check because its container is unsigned. Its enclosed app has an ad hoc signature. A separate copy with an ad hoc container signature failed the signing team check. Successful verification of a Developer ID release is still pending.
