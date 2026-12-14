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

	"app/models"
)

func TestLocalRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Application Support", "Harbor")
	base := t.TempDir()
	var original []byte
	for i := range 2 {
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
