package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createProvisions(ctx context.Context) error {
	return schema.Create(ctx, "provisions", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.ForeignID("operation_id").Constrained()
		t.String("root")
		t.String("token").Unique()
		t.String("status")
		t.JSON("spec")
		t.Text("public_key")
		t.Timestamps()
		t.Unique("server_id", "root")
	})
}
