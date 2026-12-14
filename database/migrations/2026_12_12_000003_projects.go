package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createProjects(ctx context.Context) error {
	return schema.Create(ctx, "projects", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		for _, key := range []string{"name", "root", "owner", "kind", "domain", "repo", "branch"} {
			t.String(key)
		}
		t.JSON("links")
		t.JSON("settings")
		t.Timestamps()
		t.Unique("server_id", "root")
	})
}
