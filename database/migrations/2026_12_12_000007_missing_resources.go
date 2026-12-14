package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addMissingResources(ctx context.Context) error {
	return schema.Alter(ctx, "observations", func(t *schema.Blueprint) {
		t.JSON("missing").Default("[]")
	})
}
