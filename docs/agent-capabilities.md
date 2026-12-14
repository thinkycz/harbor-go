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
