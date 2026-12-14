package readiness

import (
	"testing"
	"time"

	"app/models"
	"app/services"
)

func TestLatestSnapshotOwnsItsVerification(t *testing.T) {
	now := time.Now()
	p := models.Project{ID: 5}
	old := services.LocalBackup{File: "20261214T130000Z-project-5-fixture-sample.sql.gz.age", Created: now.Add(-time.Hour), Key: true, BackupReceipt: services.BackupReceipt{Verified: now.Format(time.RFC3339), Project: 5, RestoreMS: 456}}
	if b := recovery(p, []services.LocalBackup{old}, true, now); b.Scope != "Database" || b.Verified == "" || b.RestoreMS != 456 {
		t.Fatal(b)
	}
	latest := services.LocalBackup{File: "20261214T150000Z-project-5-fixture-sample.tar.gz.age", Created: now}
	for _, files := range [][]services.LocalBackup{{latest, old}, {old, latest}} {
		if b := recovery(p, files, true, now); b.Scope != "Release files" || b.Verified != "" || b.Key || b.RestoreMS != 0 {
			t.Fatal(b)
		}
	}
}
