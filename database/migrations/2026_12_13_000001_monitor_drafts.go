package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createMonitorDrafts(ctx context.Context) error {
	return schema.Create(ctx, "monitor_drafts", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("server_id").Constrained()
		t.Text("configuration")
		t.Timestamps()
	})
}
