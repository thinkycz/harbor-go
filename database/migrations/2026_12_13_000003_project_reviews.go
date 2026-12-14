package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createProjectReviews(ctx context.Context) error {
	return schema.Create(ctx, "project_reviews", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.Integer("project_id")
		for _, name := range []string{"area", "scope", "state", "database_name", "runtime", "migration", "generation"} {
			t.String(name)
		}
		t.Timestamps()
	})
}
