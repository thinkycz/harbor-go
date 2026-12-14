# Harbor agent capabilities

Harbor serves local MCP requests over the private desktop bridge. Restart the rebuilt desktop app and reconnect the client to discover new tools. Use list_capabilities and describe_capability for the running version. Native credential entry, enabling the Codex connection and personal evidence attestations remain under the Mac owner's control.

| Workflow | Inspect | Request a change |
| --- | --- | --- |
| Servers | list_servers, test_connection, get_server_health, get_server_capabilities | plan_add_server, plan_update_server, refresh_inventory |
| Preferences | get_preferences | plan_preferences_update |
| Host setup | get_server_readiness, get_server_provision_status | plan_server_provision, plan_software_install |
| Discovery | discover_websites, list_projects, inspect_project, match_project, detect_project, check_project_compatibility, plan_adoption | plan_batch_adoption, plan_update_project, plan_remove_mapping |
| Monitoring | list_issues, get_monitoring_history, get_monitoring_config, get_diagnostics | plan_monitoring_update, run_monitoring_check |
| Administration | list_admin_actions, get_schedule_policy | plan_admin_action, plan_resource_change, plan_service_action, plan_schedule_update, plan_fix |
| Releases | preview_deployment, get_deployment_script, compare_revisions, get_deployment_history, verify_project | plan_provision, plan_script_update, plan_deployment, plan_rebuild, plan_rollback, plan_retire_project |
| Recovery | list_backups, get_recovery_status | plan_backup, plan_verify_backup, plan_restore_backup, plan_backup_retention |
| Activity | list_active_operations, list_operations, get_operation_events, get_operation, get_logs | cancel_operation |
| Handover | get_handover_report, get_handover_blockers | Owner attestation in Harbor |
| Custom SSH | get_command_result | plan_ssh_command, plan_acknowledge_command |

## Review and verification

Execute a returned ticket once with execute_approved_operation. It expires after ten minutes. Some tools such as test_connection, get_deployment_script and cancel_operation also return tickets. A read of saved deployment scripts requires permission because scripts may contain private data. Use configuration as a JSON string following the tool description. Call list_admin_actions to discover both named tasks and the allowed actions for each resource type. Use test_connection to request fingerprint review on a new host. Connection tools use Mac SSH configuration and preserve existing key references. Apply only a complete reviewed monitor configuration. Confirm an expected redirect for one exact monitored URL and verify with a fresh sample.

Custom SSH supports one printable shell command in an absolute working directory on a registered Ubuntu or Debian host with Python 3 and setpriv. The timeout is 1–75 seconds. The command runs as the SSH user with no new privileges or through an unlocked administrator session with separate approval. This is general shell access. Review effects, target and inputs carefully. The agent can receive up to 8 KiB of combined output after a separate Mac review. Activity retains the outcome without command text or output. A transport interruption can leave remote work running. After independent verification, the owner can acknowledge an uncertain command from Activity or through plan_acknowledge_command. Acknowledgement preserves the unknown outcome in the summary.

## Coverage checks

TestOperationalRouteCoverage checks web write handlers against the registered tools or documented owner-only boundaries. The mapping establishes coverage at the handler level. It does not certify every parameter combination. TestAgentCapabilityProtocol exercises discovery over the MCP protocol. The disposable codex acceptance test verifies regular and elevated commands, output review, setup stages and ticket replay rejection. The app acceptance suite exercises additional desktop and agent workflows.

## Daily-use verification · 14 December 2026

The packaged desktop bridge received 67 separate tool calls against an isolated Ubuntu fixture. It returned 36 structured responses, 15 review proposals and 16 blocked results. A response can describe an unmet prerequisite. Additional tests exercise successful and rejected workflows independently.

**Verified** means the named behavior was asserted. **Partial** means the transport, planning stage or a subset of the workflow passed. **Blocked** means only an unavailable or ineligible fixture was exercised. **Human-only** identifies an intentional boundary. No production mutation is implied.

| Result | Tools | Evidence and limits |
| --- | --- | --- |
| Verified | list_capabilities, describe_capability, list_servers, list_projects | Compared the catalog against tools/list and loaded the server and project used for subsequent calls. |
| Verified | plan_ssh_command, get_command_result, execute_approved_operation | Ubuntu exercised user and administrator identities, separate denial, output review, expired or reused ticket rejection and lost acknowledgement. Approval responses came from an isolated test renderer. |
| Verified | get_monitoring_config, plan_monitoring_update, refresh_inventory | Applied two reviewed configurations on the disposable host. Compared the exact 302 mismatch with desktop observations, then verified the changed expectation after a fresh scan. |
| Verified | plan_deployment, plan_rollback, verify_project, get_operation | Disposable deployment and rollback verified the Git revision and public response, including a lost acknowledgement. |
| Verified | get_operation_events | The packaged bridge returned the cancelled desktop task's terminal event. |
| Partial | plan_server_provision, plan_software_install, get_server_provision_status | Ubuntu refresh, base and Go installation passed through application actions with ticket replay checks. The separate packaged session had no eligible setup target. |
| Partial | plan_acknowledge_command, cancel_operation | An unknown operation produced an acknowledgement proposal. Replay and scope tests cover the action. Desktop cancellation passed. An invalid MCP cancellation target was rejected. |
| Verified | get_server_health, list_issues, get_server_capabilities, get_diagnostics, get_monitoring_history | Checked usage, stale evidence, HTTP 500, access restrictions, redirect status, runtime version and management helper against the WebKit fixture. |
| Verified | list_active_operations, list_operations, get_logs | Confirmed an empty running list and inspected the failed operation and stage shown in Activity. |
| Verified | discover_websites, plan_adoption, inspect_project | Matched a known root, requested a mapping review for an exact domain, and checked a separate mapped site. |
| Verified | get_handover_report, get_handover_blockers | Checked that outstanding evidence equals the failed checks in the complete report. |
| Verified | get_preferences, list_admin_actions | Confirmed private key reference exclusion and availability of nginx testing. |
| Verified | get_deployment_history, get_recovery_status, list_backups | Empty state matched the fixture without snapshots or releases. Populated restore and retention actions still need separate tests. |
| Partial | get_server_readiness, get_schedule_policy, detect_project, match_project, check_project_compatibility, plan_provision, plan_rebuild | Lab project and compatibility responses received. Full provisioning and rebuild through the bridge remain open. |
| Partial | test_connection, plan_add_server, plan_update_server, plan_preferences_update, plan_remove_mapping | Review tickets returned. No saved connection, mapping or preference was changed through these tickets. |
| Partial | plan_admin_action, plan_fix, plan_resource_change, run_monitoring_check, plan_backup, plan_backup_retention, get_deployment_script, plan_script_update | Review tickets returned. Execution and data-sharing variants still need independent verification. |
| Partial | plan_batch_adoption, plan_update_project, plan_schedule_update, plan_service_action | The packaged WebKit fixture requested reviews for mapping, Laravel scheduling and managed Mailpit. Verified ticket expiry and target text. No ticket was executed. |
| Blocked | plan_retire_project | The lab site lacked exclusive Harbor ownership proof. |
| Blocked | compare_revisions, preview_deployment | The static mapping lacked a live remote revision. |
| Blocked | plan_restore_backup, plan_verify_backup | No matching keyed snapshot. Separate restore engine tests passed. |
| Human-only | Mac approval, separate administrator approval, Keychain input, Codex connection and personal handover attestations | The bridge cannot authorize its own requests. |

Run `node scripts/check-ui.mjs` after packaging to compare the screens and MCP views on one isolated profile. Run `bash scripts/acceptance.sh app` and `bash scripts/acceptance.sh codex` on a disposable lab host. The packaged sweep prints tool names and result categories only. Never copy a lab approval responder to the installed application.
