package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createOperationPlans(ctx context.Context) error {
	return schema.Create(ctx, "operation_plans", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.Integer("project_id")
		t.String("task")
		t.String("ticket")
		t.String("digest")
		t.String("state")
		t.Timestamps()
	})
}
