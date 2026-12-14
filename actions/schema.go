package actions

import (
	"app/models"
	"app/ops"
	"app/services"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
)

//go:embed remote/preview_schema.py
var schemaPreview string

var ErrMigrationReview = errors.New("Check the live revision and migration files. Automatic review supports additive Laravel migrations and restricted backfills.")

func previewSchema(ctx context.Context, s models.Server, p models.Project, old, new string) (string, error) {
	if !shaPattern.MatchString(old) {
		return "", checkFailure("baseline")
	}
	out, err := services.From(ctx).Remote(ctx, s, ownership+"\n"+ops.Migrations+"\n"+schemaPreview, map[string]any{"project": p, "old": old, "new": new})
	var result struct {
		Manifest *string
		Blockers []struct{ Code, Path string }
	}
	if err != nil || len(out) > 32768 || json.Unmarshal(out, &result) != nil {
		return "", checkFailure("schema_access")
	}
	if len(result.Blockers) > 0 {
		c := &ReleaseCheck{Previous: old, Revision: new}
		for _, b := range result.Blockers {
			if len(c.Blockers) >= 24 {
				break
			}
			if solutions[b.Code] == "" || b.Path != "" && !migrationFile.MatchString(b.Path) {
				return "", ErrMigrationReview
			}
			c.Blockers = append(c.Blockers, Blocker{b.Code, b.Path, solutions[b.Code]})
		}
		return "", c
	}
	if result.Manifest == nil {
		return "", ErrMigrationReview
	}
	return *result.Manifest, nil
}

func (plan ReleasePlan) MigrationSummary() string {
	if plan.Migrations == "" {
		return ""
	}
	var change struct {
		Review []string
	}
	if json.Unmarshal([]byte(plan.Migrations), &change) != nil {
		return ""
	}
	if len(change.Review) == 0 {
		return ""
	}
	return "\n" + strings.Join(change.Review, "\n") + "\nRehearse on an isolated local restore before applying. Code rollback keeps schema and data changes."
}
