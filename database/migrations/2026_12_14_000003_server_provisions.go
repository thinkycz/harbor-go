package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createServerProvisions(ctx context.Context) error {
	return schema.Create(ctx, "server_provisions", func(t *schema.Blueprint) {
		t.ID()
		t.Integer("server_id").Index()
		t.Integer("operation_id")
		t.String("identity")
		t.String("stage")
		t.String("status")
		t.JSON("spec")
		t.Timestamps()
	})
}
