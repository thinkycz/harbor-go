package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createScriptVersions(ctx context.Context) error {
	return schema.Create(ctx, "script_versions", func(t *schema.Blueprint) {
		t.ID()
		t.Integer("project_id")
		t.Text("build")
		t.Text("migrate")
		t.Text("post")
		t.Timestamps()
	})
}
