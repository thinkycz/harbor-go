package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addLocaleToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("locale").Length(2).Default("cs")
	})
}
