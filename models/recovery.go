package models

import "strings"

func (op Operation) RecoveryAdvice() string {
	if op.Kind != "Deploy" && op.Kind != "Rollback" {
		return ""
	}
	if op.Status == "unknown" {
		return "The server has not confirmed the result. Check the active revision and service health before retrying."
	}
	if op.Status != "failed" {
		return ""
	}
	text := strings.ToLower(op.Summary)
	switch {
	case strings.Contains(text, "recovery failed"):
		return "Check traffic and the live release immediately. Verify database compatibility before restoring a previous release."
	case strings.Contains(text, "inspect the isolated schema"):
		return "Verify the live revision and check the isolated storage and MySQL receipt. Preserve both databases. Rehearse the corrected commit and request a new plan before switching traffic."
	case strings.Contains(text, "migration history mismatch"):
		return "Compare a restored backup with the deployed migration filenames. Declare only verified database-only names in database/harbor-legacy-migrations.json. Investigate missing or duplicate entries separately. Never edit production history."
	case strings.Contains(text, "migration rehearsal"):
		return "Compare the restored database with the planned migration. Resolve missing ledger entries or conflicting columns before another release."
	case strings.Contains(text, "backup") || strings.Contains(text, "restore test"):
		return "The new release did not start. Check administrator access, disk space and the latest local restore test."
	case strings.Contains(text, "schema") || strings.Contains(text, "migration") || strings.Contains(text, "ledger"):
		return "Pause retries. Compare applied columns and the migration ledger with the reviewed plan. Confirm the migration login is locked. Rolling back code keeps database changes."
	case strings.Contains(text, "restored and verified"):
		return "The previous release is serving traffic again. Review the failed step and website logs before redeploying."
	case strings.Contains(text, "build"):
		return "Check the build commands and dependencies at the selected revision. The candidate was not activated."
	case strings.Contains(text, "branch") || strings.Contains(text, "repository"):
		return "Verify repository access and review the current branch revision before deploying again."
	default:
		return "Check the failed step below, then verify the active release and website logs before retrying."
	}
}
