package feature_test

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"context"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestDashboardUsesSavedEvidenceAndKeepsRedirectsSeparate(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		t.Fatal("unexpected SSH")
		return nil, nil
	}
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: now}
	if e := model.Create(ctx, &s); e != nil {
		t.Fatal(e)
	}
	row := models.Observation{ServerID: s.ID, Kind: "monitoring", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
		{"name": "Monitor", "state": "Needs confirmation"},
		{"url": "https://demo.test/account", "observedStatus": "302", "expectedStatus": "200", "review": "redirect"},
	})}
	if e := model.Create(ctx, &row); e != nil {
		t.Fatal(e)
	}
	if _, e := actions.QueueScan(ctx, s); e != nil {
		t.Fatal(e)
	}
	c.Get("/").AssertOK().AssertInertia("Dashboard").AssertProp("checking.1", true).AssertProp("issues.1.0.severity", "needs_confirmation").AssertProp("issues.1.0.check", "https://demo.test/account").AssertPropMissing("inventory.0")
	c.Get("/servers").AssertOK().AssertInertia("Servers").AssertPropMissing("issues")
}
func TestUncertainCommandReviewDoesNotRepeatOrMarkSuccess(t *testing.T) {
	ctx := tests.New(t).Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: date.Now(ctx)}
	if e := model.Create(ctx, &s); e != nil {
		t.Fatal(e)
	}
	op := models.Operation{ServerID: s.ID, Kind: "Custom SSH", Status: "unknown", Target: s.Name}
	if e := model.Create(ctx, &op); e != nil {
		t.Fatal(e)
	}
	if actions.ReviewCommand(ctx, s.ID+1, op.ID) == nil {
		t.Fatal("accepted wrong server")
	}
	if e := actions.ReviewCommand(ctx, s.ID, op.ID); e != nil {
		t.Fatal(e)
	}
	if actions.ReviewCommand(ctx, s.ID, op.ID) == nil {
		t.Fatal("accepted replay")
	}
	stored, e := model.Find[models.Operation](ctx, op.ID)
	if e != nil || stored.Status != "reviewed" {
		t.Fatal(e, stored)
	}
}
