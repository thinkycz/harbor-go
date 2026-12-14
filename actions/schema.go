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
		return "", ErrMigrationReview
	}
	out, err := services.From(ctx).Remote(ctx, s, ownership+"\n"+ops.Migrations+"\n"+schemaPreview, map[string]any{"project": p, "old": old, "new": new})
	var result struct{ Manifest *string }
	if err != nil || len(out) > 32768 || json.Unmarshal(out, &result) != nil || result.Manifest == nil {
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
