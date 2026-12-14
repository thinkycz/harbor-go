package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/database/migrations"
	"app/models"
)

func TestLocalRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Application Support", "Harbor")
	base := t.TempDir()
	var original []byte
	all := migrations.All
	defer func() { migrations.All = all }()
	if len(all) < 19 || all[18].Name != "2026_12_14_000003_server_provisions" {
		t.Fatal("unexpected upgrade boundary")
	}
	for i := range 3 {
		migrations.All = all
		if i == 0 {
			migrations.All = all[:18]
		}
		app, err := openHarbor(dir, base, "127.0.0.1:8000")
		if err != nil {
			t.Fatal(err)
		}
		ctx := app.Context(t.Context())
		if err := app.Call(ctx, console.New(nil, io.Discard, io.Discard), "migrate", "--force"); err != nil {
			t.Fatal(err)
		}
		key, err := os.ReadFile(filepath.Join(dir, "app.key"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			original = key
			if err := model.Create(ctx, &models.Server{Name: "saved", Host: "alias", CheckedAt: date.Now(ctx)}); err != nil {
				t.Fatal(err)
			}
		} else {
			if history, err := model.Query[models.ServerProvision]().Get(ctx); err != nil || len(history) != 0 {
				t.Fatal(history, err)
			}
			records, err := model.Query[models.Server]().Get(ctx)
			if err != nil || len(records) != 1 || records[0].Name != "saved" || !bytes.Equal(key, original) {
				t.Fatalf("restart lost key or data: %v", err)
			}
		}
		if err := app.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
