package main

import (
	"app/models"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"testing"
	"time"
)

func TestUbuntuHealthSummary(t *testing.T) {
	ctx := tests.New(t).Context()
	now := time.Now()
	old := now.Add(-time.Hour)
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: now}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	for _, o := range []models.Observation{
		{ServerID: s.ID, Kind: "security", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
			{"name": "AppArmor profiles", "state": "3 enforcing", "details": "private"},
			{"name": "Authorized key 1", "fingerprint": "private"},
		})},
		{ServerID: s.ID, Kind: "maintenance", CheckedAt: &old, Items: db.NewJSON([]models.Resource{{"name": "Package upgrades", "state": "outdated"}})},
	} {
		if err := model.Create(ctx, &o); err != nil {
			t.Fatal(err)
		}
	}
	status, err := agentStatus(ctx, s, models.Project{}, false)
	rows, _ := status["ubuntuChecks"].([]object)
	if err != nil || len(rows) != 1 || len(rows[0]) != 3 || rows[0]["state"] != "3 enforcing" {
		t.Fatal(status, err)
	}
}
