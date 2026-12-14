package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createActivityRecords(ctx context.Context) error {
	return schema.Create(ctx, "activity_records", func(t *schema.Blueprint) {
		t.ID()
		t.String("task_id").Unique()
		t.Integer("operation_id").Index()
		t.String("state").Index()
		t.JSON("snapshot")
		t.Timestamps()
	})
}
