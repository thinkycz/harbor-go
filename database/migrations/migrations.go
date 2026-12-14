package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000003_add_locale_to_users", Run: addLocaleToUsers},
	{Name: "2026_12_12_000001_create_servers", Run: createServers},
	{Name: "2026_12_12_000002_inventory", Run: createInventory},
	{Name: "2026_12_12_000003_projects", Run: createProjects},
	{Name: "2026_12_12_000004_deployments", Run: createDeployments},
	{Name: "2026_12_12_000005_provisions", Run: createProvisions},
	{Name: "2026_12_12_000006_preferences", Run: createPreferences},
	{Name: "2026_12_12_000007_missing_resources", Run: addMissingResources},
	{Name: "2026_12_13_000001_monitor_drafts", Run: createMonitorDrafts},
	{Name: "2026_12_13_000002_handover_checks", Run: createHandoverChecks},
	{Name: "2026_12_13_000003_project_reviews", Run: createProjectReviews},
	{Name: "2026_12_13_000004_operation_plans", Run: createOperationPlans},
	{Name: "2026_12_13_000005_script_versions", Run: createScriptVersions},
	{Name: "2026_12_14_000001_issue_history", Run: addIssueHistory},
	{Name: "2026_12_14_000002_activity_records", Run: createActivityRecords},
	{Name: "2026_12_14_000003_server_provisions", Run: createServerProvisions},
	{Name: "2026_12_14_000004_incident_notifications", Run: addIncidentNotifications},
}
