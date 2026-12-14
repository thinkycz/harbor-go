package actions

import (
	"app/services"
	"context"
	"errors"
	"regexp"
	"strings"
)

type Blocker struct {
	Code string `json:"code"`
	Path string `json:"path,omitempty"`
	Next string `json:"nextAction"`
}
type ReleaseCheck struct {
	Blockers []Blocker
	Previous string
	Revision string
}

func (c *ReleaseCheck) Error() string {
	lines := []string{}
	for _, b := range c.Blockers {
		label := b.Next
		if b.Path != "" {
			label = b.Path + " · " + label
		}
		lines = append(lines, label)
	}
	if c.Rewritten() {
		lines = append([]string{c.Alternative()}, lines...)
	}
	return strings.Join(lines, "\n")
}
func (c *ReleaseCheck) Is(target error) bool { return target == ErrMigrationReview && c.Previous != "" }

var migrationFile = regexp.MustCompile(`^database/migrations/[0-9]{4}_[0-9]{2}_[0-9]{2}_[0-9]{6}_[a-z0-9_]{1,90}\.php$`)
var solutions = map[string]string{
	"legacy_history":        "Check database/harbor-legacy-migrations.json. Use version 1 and a migrations array of unique historical names without .php. Preserve previous entries and exclude all Git migration files. Verify names against a restored snapshot.",
	"partial_rebuild":       "Inspect the failed operation and verify the active release, separate storage and any staged MySQL account. Preserve both databases. Rehearse a corrected commit before requesting a new switch.",
	"rehearsal":             "Rehearse the exact candidate with isolated MySQL 8 and run scripts/capture-rebuild.py on the disposable *_ci schema. Save the verified recipe in Harbor Rehearsals as <liveRevision>-<candidateRevision>.json and replan.",
	"rebuild_setup":         "Review linked workers, scheduled jobs, HTTPS and earlier database switches. Use a separate staging website if these resources cannot be isolated.",
	"history_changed":       "Compare this file with the live commit. Preserve the original migration and move new behavior into a separate forward migration.",
	"history_removed":       "Restore the original migration from the live commit. Use a new forward migration for changes.",
	"implicit_foreign_key":  "Specify the referenced table explicitly in constrained('table_name'). Verify the referenced column is id.",
	"foreign_key_action":    "Cascading or custom foreign key actions require separate review. Preserve the intended deletion behavior.",
	"rollback_body":         "Use an empty down() only if compatible with the recovery policy. Otherwise request separate review.",
	"migration_order":       "Give the new migration a timestamp after the last deployed migration.",
	"migration_size":        "Split this migration into reviewed files of at most 8192 bytes.",
	"migration_filename":    "Use a timestamped Laravel migration filename in database/migrations.",
	"too_many_migrations":   "Split the release into batches of up to six new migrations.",
	"unsupported_migration": "Review the new migration against Harbor’s supported additive schema operations. Keep unsupported changes separate.",
	"migration_tree":        "Check migration filenames and file modes. Use regular, non-executable files without symlinks.",
	"migration_batch":       "Review the migration batch for conflicting table edits, unsupported SQL or a missing baseline.",
	"live_revision":         "Refresh the website inventory and compare the active checkout with the last successful deployment.",
	"branch_changed":        "The branch moved during verification. Compare revisions and request a fresh plan.",
	"schema_access":         "Check SSH, repository access and availability of both commits before retrying migration verification.",
	"database":              "Open the website’s Database tab and verify the isolated MySQL login for the current and previous releases.",
	"administrator":         "Unlock administrator access in Harbor, then resume the check.",
	"busy":                  "Check the existing operation in Activity. Wait for a verified result before planning again.",
	"repository":            "Check the saved repository, branch and SSH read access, then compare revisions.",
	"checkout":              "Choose the matching local checkout and publish the reviewed commit to the configured branch.",
	"mapping":               "Review the website mapping and disable competing deployments in Settings.",
	"workflow":              "Review changes to the saved workflow and migrations under Deployments before using Deploy Now.",
	"rollback":              "No verified earlier release. Review deployment history.",
	"changed":               "The branch or settings changed. Compare revisions and request a new plan.",
	"baseline":              "Verify the last successful revision in Deployments before comparing migrations.",
	"migration_review":      "Review migration commands and supported schema changes in Deployments.",
	"configuration":         "Refresh the website and check its saved configuration before planning again.",
}

func checkFailure(code string) *ReleaseCheck {
	return &ReleaseCheck{Blockers: []Blocker{{Code: code, Next: solutions[code]}}}
}
func ReleaseProblem(err error) *ReleaseCheck {
	var check *ReleaseCheck
	switch {
	case errors.As(err, &check):
		return check
	case errors.Is(err, services.ErrLocked):
		return checkFailure("administrator")
	case errors.Is(err, ErrBusy):
		return checkFailure("busy")
	case errors.Is(err, ErrMigrationReview):
		return checkFailure("migration_review")
	default:
		return checkFailure("configuration")
	}
}

func (c *ReleaseCheck) Record(ctx context.Context) {
	for _, b := range c.Blockers {
		label := b.Next
		if b.Path != "" {
			label = b.Path + " · " + label
		}
		services.Milestone(ctx, "review", label)
	}
	label := "Release checks need attention"
	if c.Previous != "" {
		label = "Migration review required · no deployment started"
		if len(c.Blockers) > 1 {
			label = "Migration review required · expand step history for affected files"
		}
	}
	if c.Blockers[0].Code == "administrator" {
		label = "Waiting for administrator access"
	}
	next := c.Blockers[0].Next
	if c.Rewritten() {
		next += " " + c.Alternative()
	}
	services.Blocked(ctx, label, next)
}

func DatabaseCheckRequired() *ReleaseCheck { return checkFailure("database") }
func ReviewChanged() *ReleaseCheck         { return checkFailure("changed") }
