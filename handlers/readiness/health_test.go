package readiness

import (
	"strings"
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

func TestManagedCertificateScope(t *testing.T) {
	certs := []models.Resource{{"domains": "unrelated.test"}, {"domains": "app.test www.app.test"}, {"domains": "api.test"}}
	got := managedCertificates(certs, []models.Project{{Domain: "app.test"}}, models.Resource{"routeHosts": "api.test"})
	if len(got) != 2 || got[0]["domains"] != "app.test www.app.test" || got[1]["domains"] != "api.test" {
		t.Fatal(got)
	}
}

func TestOfflineWindowsRemainSelectable(t *testing.T) {
	m := models.Resource{"healthySince": "1000", "history": "[[1000,1,1,0],[1900,1,1,0],[2800,1,1,0],[3700,1,1,0],[4600,1,1,0],[5500,1,1,0]]"}
	m["history"] = "[" + strings.Repeat("[999,1,1,1],", 420) + m["history"][1:]
	windows := offlineWindows(m, 5500)
	if len(windows) != 2 || windows[0] != (Interval{1900, 5500}) || windows[1] != (Interval{1000, 4600}) {
		t.Fatal(windows)
	}
	if len(offlineWindows(m, 5501)) != 0 {
		t.Fatal("unobserved end time")
	}
}

func TestRecoveryCoverageSeparatesProof(t *testing.T) {
	now := time.Now()
	rev := strings.Repeat("a", 40)
	p := models.Project{ID: 5}
	records := []models.HandoverCheck{{ProjectID: p.ID, Criterion: "published", Scope: "repo", Reference: rev, CreatedAt: now}}
	if publishedRevision(5, "repo", records, now) != rev || publishedRevision(5, "changed", records, now) != "" || publishedRevision(5, "repo", records, now.Add(91*24*time.Hour)) != "" {
		t.Fatal("repository evidence escaped its scope")
	}
	b := Recovery{Scope: "Release files", Readable: true, Key: true, Verified: now.Format(time.RFC3339)}
	live := models.Resource{"revision": rev, "current": "/site/current"}
	b.components(p, "identity", rev, live, records, now)
	if len(b.Components) != 8 || !b.Components[0].Passed || b.Components[1].Passed || b.Components[7].Passed {
		t.Fatal(b)
	}
	records = append(records, models.HandoverCheck{ProjectID: 5, Criterion: "uploadsRestore", Scope: b.Components[3].EvidenceScope, Reference: "verified", CreatedAt: now})
	live["revision"] = "changed"
	b.Scope = "Database"
	b.components(p, "identity", rev, live, records, now)
	if b.Components[0].Passed || !b.Components[1].Passed || !b.Components[3].Passed || b.Components[7].Passed {
		t.Fatal(b)
	}
	live["storage"] = "new"
	b.components(p, "identity", rev, live, records, now)
	if b.Components[3].Passed {
		t.Fatal("uploads evidence followed a storage change")
	}
}
