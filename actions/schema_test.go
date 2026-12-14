package actions

import (
	"app/ops"
	_ "embed"
	"strings"
	"testing"
)

//go:embed remote/schema_test.py
var schemaTest string

func TestMigrationReview(t *testing.T) {
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		t.Fatal(err)
	}
	python(t, string(db)+"\n"+ops.Migrations+"\n"+schemaTest)
	plan := ReleasePlan{Migrations: `{"review":["sales.notes"]}`}
	if !strings.Contains(plan.MigrationSummary(), "sales.notes") || (ReleasePlan{}).MigrationSummary() != "" {
		t.Fatal("incorrect review summary")
	}
}
