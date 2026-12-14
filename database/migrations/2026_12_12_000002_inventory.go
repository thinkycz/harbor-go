package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createInventory(ctx context.Context) error {
	if err := schema.Create(ctx, "operations", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.String("kind")
		t.String("target")
		t.String("status").Index()
		t.Text("summary")
		t.JSON("steps")
		t.Timestamp("started_at").Nullable()
		t.Timestamp("finished_at").Nullable()
		t.Timestamps()
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "observations", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.String("kind")
		t.Timestamp("checked_at").Nullable()
		t.JSON("items")
		t.String("issue")
		t.Timestamps()
		t.Unique("server_id", "kind")
	})
}
