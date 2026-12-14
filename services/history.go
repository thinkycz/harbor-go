package services

import (
	"context"
	"fmt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"os"
	"time"
)

type ActivityRecord struct {
	ID          int64
	TaskID      string
	OperationID int64
	State       string
	Snapshot    db.JSON[Task]
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (t Task) State() string {
	if len(t.Events) == 0 {
		return "unknown"
	}
	state := t.Events[len(t.Events)-1].Status
	if state == "done" {
		return "running"
	}
	return state
}

func saveTask(t *Task) {
	if feed.host == nil {
		return
	}
	record := ActivityRecord{ID: t.record, TaskID: t.ID, OperationID: t.Operation, State: t.State(), Snapshot: db.NewJSON(*t), CreatedAt: t.Started}
	var err error
	if record.ID == 0 {
		err = model.Create(feed.host, &record)
	} else {
		err = model.Save(feed.host, &record)
	}
	if err != nil {
		Notify("Activity could not be saved. Check free space on this Mac.")
		return
	}
	t.record = record.ID
	if os.Getenv("HARBOR_DESKTOP") == "1" {
		active := 0
		for _, item := range feed.tasks {
			if item.Finished == nil {
				active++
			}
		}
		fmt.Println("HARBOR_BUSY", active)
	}
}

// Reload incomplete tasks as evidence only. The deployment reconciler owns remote state.
func RestoreActivity(ctx context.Context) error {
	if err := ReconcileActivity(ctx); err != nil {
		return err
	}
	feed.Lock()
	feed.host = ctx
	feed.Unlock()
	return nil
}
func ReconcileActivity(ctx context.Context) error {
	outstanding, err := model.Query[ActivityRecord]().WhereNotIn("state", []string{"blocked", "success", "failed", "cancelled", "warning", "unknown", "interrupted"}).Get(ctx)
	if err != nil {
		return err
	}
	for _, r := range outstanding {
		now := time.Now()
		r.State = "interrupted"
		r.Snapshot.V.Finished = &now
		r.Snapshot.V.Cancellable = false
		r.Snapshot.V.Next = r.Snapshot.V.recovery()
		r.Snapshot.V.Events = append(r.Snapshot.V.Events, Event{now, "Harbor closed. Verify the last completed step and live state before retrying.", "interrupted"})
		if err := model.Save(ctx, &r); err != nil {
			return err
		}
	}
	return nil
}
func History(ctx context.Context, op int64) ([]Task, error) { return TaskHistory(ctx, op, "") }
func TaskHistory(ctx context.Context, op int64, id string) ([]Task, error) {
	q := model.Query[ActivityRecord]()
	if id != "" {
		q = q.WhereEq("task_id", id)
	}
	if op > 0 {
		q = q.WhereEq("operation_id", op)
	}
	rows, err := q.OrderByDesc("id").Limit(150).Get(ctx)
	list := []Task{}
	for _, r := range rows {
		list = append(list, r.Snapshot.V)
	}
	return list, err
}
