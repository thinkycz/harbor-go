package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addIncidentNotifications(ctx context.Context) error {
	return schema.Alter(ctx, "preferences", func(t *schema.Blueprint) {
		t.Boolean("incident_notifications").Default(false)
	})
}
