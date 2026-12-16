# Hosting a website with Harbor

Harbor runs locally on an Apple Silicon Mac. The owner supplies a VPS with SSH access. Cloud accounts, billing, VM creation and provider firewall changes are outside Harbor.

## Before opening Harbor

Keep console access to the VPS available for recovery. Verify its SSH fingerprint with the provider. Prepare a private SSH identity or agent and a non-root account with sudo and a password, or start with root on an empty machine. Keep a second connection available until access checks finish.

On a new Mac, choose **Create profile** only if you intend to start with an empty inventory. If your old profile is missing, quit and restore it first. Harbor refuses to replace an existing directory, incomplete database or key. Quit the old version and save a private copy of the complete Harbor profile before updating. Keep database and application key together. Test upgrades on synthetic records in an isolated profile.

## Add a server

1. Open **Add Server** and enter the SSH host or alias, port, account and identity. Verify the host key independently. Use **Connect an existing server** for any machine already serving applications.
2. Choose **Provision a fresh server** only for an empty Ubuntu 22.04 or 24.04 or Debian 12 or 13 VPS. Review the environment, timezone, architecture, resources and administrative account. A root bootstrap creates harboradmin and verifies its login before access restrictions. For a trusted root connection, Harbor generates the new sudo password in Keychain and transfers trust to the verified harboradmin connection. Manual setup still uses the native password dialog.
3. In **Software**, approve the package index refresh and inspect the resulting package plan. Review the firewall ports, public-key SSH, system updates, nginx, Certbot, scheduled jobs and monitoring. Application dependencies are selected later.
4. Watch **Activity**. A reboot uses a separate ticket under the same trust policy. Wait for a different boot identity, SSH access and the service checks. Refresh the server inventory and unlock protected checks as needed. Expand **Server readiness** to see outstanding evidence. Results expire after 15 minutes.
5. For an interrupted operation, compare Activity with the current SSH session, boot state, package manager and server configuration. If access fails, use the provider console. Never retry an unknown write blindly. Repair incomplete package state before requesting a fresh review. For a changed host key, confirm the new identity outside Harbor first.

## Add a website

1. Select the checkout on the Mac and detect the repository, branch and revision. Harbor accepts GitHub and nested GitLab namespaces, including self-hosted GitLab. Use a published branch. A local change must be reviewed and published separately.
2. Review the app type and website environment independently of the server. New Laravel PHP development and staging sites use a dedicated database and Mailpit by default. Search is optional. Production excludes both development services. Debugging stays off. Review empty settings in the selected environment template. Never commit secrets.
3. Inspect the infrastructure requirements. Reuse compatible installed software. Review each missing component in its own operation, refresh the scan and choose **Check again**. If the distribution has no compatible PHP or extension, select a supported runtime or host. Harbor does not replace a runtime used by another site.
4. Confirm the configuration, queue workers, scheduler and HTTPS. Point DNS at the server and check provider ingress before requesting certificates. Approve preparation of the website account and deploy key. If the Mac has one matching trusted Ed25519 host key, compare its fingerprint before approving the transfer. Otherwise verify the Git host in the new website account via a trusted channel. Register the displayed **public** key for read-only access on the correct repository.
5. Resume the saved website plan and approve the pinned release. Check the revision, public HTTPS response, logs, database access and background jobs. Preserve the shared environment and storage when deploying again.
6. In **Services**, refresh the managed instances, open the Mailpit inbox through the temporary tunnel or review a restart. Clearing mail permanently removes captured messages. Meilisearch reindexing needs a supported Scout model. Database backups exclude search indexes. Confirm that the indexes can be rebuilt.
7. For rollback, compare the live revision and target, verify database compatibility and inspect the route after the switch. Ordinary code rollback preserves schema changes. An intentional isolated rebuild has its own [recovery procedure](harbor-workflows.md#intentional-laravel-rebuilds). Before retirement, inspect all owned data and services and verify recovery copies. Keep shared software and other sites intact.

## Codex sequence

| Task | Tools |
| --- | --- |
| Find the saved SSH target | `list_servers`, `get_server_readiness`, `get_server_provision_status` |
| Plan the next base setup stage and follow the returned `resume` after success | `plan_server_provision` |
| Match the application to the host | `detect_project`, `get_server_capabilities`, `check_project_compatibility` |
| Review one missing dependency | `plan_software_install` |
| Prepare and finish the website | `plan_provision`, then repeat with the returned provisionId and identical selections after key registration |
| Follow the operation | `get_operation`, `get_operation_events`, `get_logs` |
| Verify or manage a site | `inspect_project`, `verify_project`, `plan_service_action` |
| Release and recover | `plan_deployment`, `plan_rollback` |

For each reviewed change, use `execute_approved_operation` once with its short-lived ticket and confirm on the Mac. Authentication and approval are separate. If the result requires authentication, unlock Harbor and request a new plan. For any uncertain result, inspect recorded state first. Keep passwords, private keys, tokens and environment values out of chat.
