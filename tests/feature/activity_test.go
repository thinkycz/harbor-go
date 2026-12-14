package feature_test

import (
	"app/services"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"testing"
	"time"
)

func TestInterruptedActivityNeverReplays(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := time.Now()
	task := services.Task{ID: "test", Title: "Deploy fixture", Operation: 21, Started: now, Events: []services.Event{{At: now, Stage: "Preparing", Status: "running"}}}
	if e := model.Create(ctx, &services.ActivityRecord{TaskID: task.ID, OperationID: 21, Snapshot: db.NewJSON(task), State: "running"}); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := services.ReconcileActivity(ctx); e != nil {
			t.Fatal(e)
		}
	}
	history, e := services.TaskHistory(ctx, 21, "test")
	if e != nil || len(history) != 1 || history[0].State() != "interrupted" || history[0].Next == "" || len(history[0].Events) != 2 {
		t.Fatal(e, history)
	}
	c.Get("/operations").AssertInertia("Operations")
}
