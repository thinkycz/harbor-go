package actions

import (
	"app/models"
	"context"
	"fmt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func CommandReview(op models.Operation) string {
	return fmt.Sprintf("Custom SSH #%d · %s\nConfirm you independently checked the remote state. This clears the operation block without reporting success or repeating the command.", op.ID, op.Target)
}
func ReviewCommand(ctx context.Context, server, id int64) error {
	n, e := model.Query[models.Operation]().WhereEq("id", id).WhereEq("server_id", server).WhereEq("kind", "Custom SSH").WhereEq("status", "unknown").Update(ctx, db.Values{"status": "reviewed", "summary": "Original outcome unknown. Remote state reviewed by the owner."})
	if e != nil {
		return e
	}
	if n != 1 {
		return ErrBusy
	}
	return nil
}
