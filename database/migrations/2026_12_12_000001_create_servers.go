package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createServers(ctx context.Context) error {
	return schema.Create(ctx, "servers", func(t *schema.Blueprint) {
		t.ID()
		t.String("name").Unique()
		t.String("host")
		t.Integer("port")
		t.String("username")
		t.String("environment")
		t.Text("key_path")
		t.String("os")
		t.String("remote_user")
		t.Timestamp("checked_at")
		t.Timestamps()
	})
}
