package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func addIssueHistory(ctx context.Context) error {
	return schema.Alter(ctx, "observations", func(t *schema.Blueprint) {
		t.JSON("issue_history").Default("[]")
	})
}
