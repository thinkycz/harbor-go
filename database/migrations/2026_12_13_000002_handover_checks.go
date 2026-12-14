package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createHandoverChecks(ctx context.Context) error {
	return schema.Create(ctx, "handover_checks", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.Integer("project_id")
		t.String("scope")
		t.String("criterion")
		t.String("reference")
		t.Timestamps()
	})
}
