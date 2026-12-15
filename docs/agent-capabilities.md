# Harbor agent capabilities

Harbor serves local MCP requests over the private desktop bridge. Restart the rebuilt desktop app and reconnect the client to discover new tools. Use list_capabilities and describe_capability for the running version. Native credential entry, enabling the Codex connection and personal evidence attestations remain under the Mac owner's control.

| Workflow | Inspect | Request a change |
| --- | --- | --- |
| Servers | list_servers, test_connection, get_server_health, get_server_capabilities | plan_add_server, plan_update_server, refresh_inventory |
| Preferences | get_preferences | plan_preferences_update |
| Host setup | get_server_readiness, get_server_provision_status | plan_server_provision, plan_software_install |
| Discovery | discover_websites, list_projects, inspect_project, match_project, detect_project, check_project_compatibility, plan_adoption | plan_batch_adoption, plan_update_project, plan_remove_mapping |
| Live monitoring | get_live_monitoring_config, compare_monitoring_config | plan_monitoring_patch |
| Monitoring | list_issues, get_monitoring_history, get_monitoring_config, get_diagnostics | plan_monitoring_update, run_monitoring_check |
| Administration | list_admin_actions, get_schedule_policy | plan_admin_action, plan_resource_change, plan_service_action, plan_schedule_update, plan_fix |
| Releases | preview_deployment, get_deployment_script, compare_revisions, get_deployment_history, verify_project | plan_autodeploy, plan_provision, plan_script_update, plan_deployment, plan_rebuild, plan_rollback, plan_retire_project |
| Recovery | list_backups, get_recovery_status | plan_backup, plan_verify_backup, plan_restore_backup, plan_backup_retention |
| Activity | list_active_operations, list_operations, get_operation_events, get_operation, get_logs | cancel_operation |
| Operational health | get_operational_health, get_independence_report, get_certificate_renewal_report, get_recovery_report, get_observation_status | Offline and evidence review on the Mac |
| Historical compatibility | get_handover_report, get_handover_blockers | Owner attestation in Harbor |
| Custom SSH | get_command_result | plan_ssh_command, plan_acknowledge_command |

## Review and verification

Execute a returned ticket once with execute_approved_operation. A trusted server returns ready and requiresMacApproval=false on its ticket. Other tickets request review. Harbor checks the current authorization again at execution. The native app alone can enable trust. It expires after ten minutes. Some tools such as test_connection, get_deployment_script and cancel_operation also return tickets. Server trust covers sharing filtered scripts, resource details and command output. Other servers request permission because this data may be private. Use configuration as a JSON string following the tool description. Call list_admin_actions to discover both named tasks and the allowed actions for each resource type. Use test_connection to request fingerprint review on a new host. Connection tools use Mac SSH configuration and preserve existing key references. Apply only a complete reviewed monitor configuration. Confirm an expected redirect for one exact monitored URL and verify with a fresh sample.

Custom SSH supports one printable shell command in an absolute working directory on a registered Ubuntu or Debian host with Python 3 and setpriv. The timeout is 1–75 seconds. The command runs as the SSH user with no new privileges or through an administrator session under the server trust policy. This is general shell access. Review effects, target and inputs carefully. The agent can receive up to 8 KiB of combined output after filtering. Untrusted servers also require a separate Mac review. Activity retains the outcome without command text or output. A transport interruption can leave remote work running. After independent verification, the owner can acknowledge an uncertain command from Activity or through plan_acknowledge_command. Acknowledgement preserves the unknown outcome in the summary.

## Coverage checks

TestOperationalRouteCoverage checks web write handlers against the registered tools or documented owner-only boundaries. The mapping establishes coverage at the handler level. It does not certify every parameter combination. TestAgentCapabilityProtocol exercises discovery over the MCP protocol. The disposable codex acceptance test verifies regular and elevated commands, output review, setup stages and ticket replay rejection. The app acceptance suite exercises additional desktop and agent workflows.

## Daily-use verification · 14 December 2026

The packaged desktop bridge received all 72 tool calls against an isolated Ubuntu fixture. It returned 41 structured responses, 15 review proposals and 16 blocked results. A response can describe an unmet prerequisite. Additional tests exercise successful and rejected workflows independently.

**Verified** means the named behavior was asserted. **Partial** means the transport, planning stage or a subset of the workflow passed. **Blocked** means only an unavailable or ineligible fixture was exercised. **Human-only** identifies an intentional boundary. No production mutation is implied.

| Result | Tools | Evidence and limits |
| --- | --- | --- |
| Verified | get_operational_health, get_independence_report, get_certificate_renewal_report, get_recovery_report, get_observation_status | Five read-only tools exercised via packaged MCP. WebKit compared their fields to the shared report. Evidence import, retirement history and offline confirmation belong to the owner. |
| Verified | list_capabilities, describe_capability, list_servers, list_projects | Compared the catalog against tools/list and loaded the server and project used for subsequent calls. |
| Verified | plan_ssh_command, get_command_result, execute_approved_operation | Ubuntu exercised user and administrator identities, separate denial, output review, expired or reused ticket rejection and lost acknowledgement. Approval responses came from an isolated test renderer. |
| Verified | get_live_monitoring_config, compare_monitoring_config, plan_monitoring_patch | The desktop session fixture checks administrator access, installed expectations, stale proposals, rejected removals and additive service changes. |
| Verified | get_monitoring_config, plan_monitoring_update, refresh_inventory | Applied two reviewed configurations on the disposable host. Compared the exact 302 mismatch with desktop observations, then verified the changed expectation after a fresh scan. |
| Verified | plan_deployment, plan_rollback, verify_project, get_operation | Disposable deployment and rollback verified the Git revision and public response, including a lost acknowledgement. |
| Verified | get_operation_events | The packaged bridge returned the cancelled desktop task's terminal event. |
| Verified | plan_server_provision, plan_software_install, get_server_provision_status, get_server_readiness | Ubuntu setup through JSON-RPC, including refresh, base, Go installation, readiness, operation history and replay rejection. |
| Verified | plan_acknowledge_command, cancel_operation | Reviewed an uncertain command without execution and stopped a queued task before it started. |
| Verified | get_server_health, list_issues, get_server_capabilities, get_diagnostics, get_monitoring_history | Checked usage, stale evidence, HTTP 500, access restrictions, redirect status, runtime version and management helper against the WebKit fixture. |
| Verified | list_active_operations, list_operations, get_logs | Confirmed an empty running list and inspected the failed operation and stage shown in Activity. |
| Verified | discover_websites, plan_adoption, inspect_project | Matched a known root, requested a mapping review for an exact domain, and checked a separate mapped site. |
| Verified | get_handover_report, get_handover_blockers | Checked that outstanding evidence equals the failed checks in the complete report. |
| Verified | get_preferences, list_admin_actions | Confirmed private key reference exclusion and availability of nginx testing. |
| Verified | get_deployment_history, get_recovery_status, list_backups | Empty state matched the fixture without snapshots or releases. Populated restore and retention actions still need separate tests. |
| Verified | test_connection, plan_add_server, plan_update_server | Probed a pinned disposable SSH identity, registered and rescanned it, renamed the server and checked the saved result. |
| Verified | plan_preferences_update, plan_script_update, get_deployment_script, plan_schedule_update, get_schedule_policy | Temporary profile readback, including separate script sharing approval and inactive Laravel scheduling. |
| Verified | plan_batch_adoption, plan_update_project, plan_remove_mapping | Imported a discovered fixture, updated its mapping, rejected stale input and checked local removal separately. |
| Verified | plan_admin_action, plan_resource_change, run_monitoring_check | Disk task, nginx configuration test with output approval, base monitor installation and reviewed check on the primary guest. |
| Verified | plan_backup, plan_backup_retention, plan_verify_backup, plan_restore_backup | Encrypted release archive, retention readback, missing key refusal, disposable verification and separate encrypted recovery image. |
| Verified | compare_revisions, preview_deployment | Compared branch target with the prior recorded deployment before release. |
| Verified | plan_service_action, plan_retire_project | Restarted managed Mailpit, verified its state, retired the exclusively owned fixture and checked preserved files and removed routing. |
| Partial | plan_autodeploy | Checkout matching, first-run defaults and prerequisite planning. External provider access and public launch remain separate. |
| Verified | detect_project, match_project, check_project_compatibility, plan_provision, plan_fix | Local Git bundle, SSH deployment key, two reviewed provisioning stages, HTTPS response, route match and Certbot renewal rehearsal with Pebble inside the guest. |
| Verified | plan_rebuild | Rewritten migration fixture, missing rehearsal refusal, isolated MySQL switch, old data preservation, paired rollback and two verified snapshots. Uses a minimal PHP command fixture with real MySQL, Git, nginx and Composer. |
| Human-only | Mac approval, separate administrator approval, Keychain input, Codex connection and personal handover attestations | The bridge cannot authorize its own requests. |

Run `node scripts/check-ui.mjs` after packaging to compare the screens and MCP views on one isolated profile. Run `bash scripts/acceptance.sh app` and `bash scripts/acceptance.sh codex` on a disposable lab host. The packaged sweep prints tool names and result categories only. Never copy a lab approval responder to the installed application.

### Saved database verification

Use `plan_admin_action` with `task=db-verify`, serverId and projectId. The Mac owner approves one read-only proposal bound to the saved schema and release pair. No text entry is required for verification. A change to the receipt or deployment invalidates the plan. A successful response includes permissionsVerified and releaseAccessVerified. For isolated rebuilds the verifier checks both recorded database and storage mappings. Separate credential changes, migrations and rollback retain their existing reviews.

## Autonomous operations

Use get_attention_items, diagnose_incident and get_maintenance_recommendations with serverId before proposing a change. Use get_verification_progress and get_recovery_coverage to separate ongoing observations from missing evidence. plan_recovery_verification takes serverId and optionally projectId. Review via execute_approved_operation once. Verification defaults to the newest local archives. Only supply includeSiteFiles=true when the owner requests new private site backups. This requires a fresh scan, administrator access and explicit native approval for the listed remote files. Each eligible site saves a separate encrypted release, local uploads, available environment and recognized service definitions on the Mac. Never request their contents or keys. Never infer a full reconstruction from a database restore.

| Result | Tools | Evidence |
|---|---|---|
| Verified | get_attention_items, get_recovery_coverage, get_maintenance_recommendations, diagnose_incident, get_verification_progress | Packaged MCP fixture and shared report tests |
| Partial | get_provision_status, plan_runtime_action, get_project_configuration_status, plan_project_configuration, get_launch_readiness, plan_open_preview, plan_launch, plan_restrict_access | Production profile, protocol and approval checks. Live launch requires the Mac owner. |
| Partial | plan_recovery_verification | Fixture proposal and local restore tests. Human Mac approval required. |
