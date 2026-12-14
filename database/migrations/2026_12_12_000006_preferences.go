package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPreferences(ctx context.Context) error {
	return schema.Create(ctx, "preferences", func(t *schema.Blueprint) {
		t.ID()
		t.String("username")
		t.String("port")
		t.String("key_path")
		t.String("folder")
		t.String("php")
		t.Timestamps()
	})
}
