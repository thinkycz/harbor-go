package feature_test

import (
	"app/models"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"testing"
)

func TestBackupActionsStayLocalAndRequireReview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "0")
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	c.Get("/servers/1/backups").AssertInertia("Backups").AssertProp("retention", 0)
	c.PostJSON("/servers/1/restores", map[string]string{"file": "../invalid", "engine": "mysql"}).AssertOK().AssertJSONPath("message", "Select a Harbor backup.")
	c.PostJSON("/servers/1/backup-retention", map[string]int{"count": 1}).AssertStatus(422)
	c.Get("/servers/1/backups").AssertInertia("Backups").AssertProp("retention", 0)
}

func TestReleaseRecoveryAdvice(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	op := models.Operation{ServerID: s.ID, Kind: "Deploy", Status: "failed", Summary: "Build failed."}
	if err := model.Create(ctx, &op); err != nil {
		t.Fatal(err)
	}
	c.Get("/operations/1").AssertInertia("Operation").AssertProp("advice", "Check the build commands and dependencies at the selected revision. The candidate was not activated.")
}
