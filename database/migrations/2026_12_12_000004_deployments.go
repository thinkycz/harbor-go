package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDeployments(ctx context.Context) error {
	return schema.Create(ctx, "deployments", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("operation_id").Constrained()
		t.Unique("operation_id")
		t.Integer("project_id").Index()
		t.String("request_id").Unique()
		t.String("status")
		t.String("revision")
		t.String("previous")
		t.String("candidate")
		t.JSON("settings")
		t.Timestamps()
	})
}
