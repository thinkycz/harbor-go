package services

import (
	"app/models"
	"context"
	"errors"
	"fmt"
	"go.laravel.com/model"
	"strings"
	"time"
)

type RestoreTarget struct {
	ID                      int64
	Domain, Engine, Binding string
	Snapshot                LocalBackup
}
type RecoveryResult struct {
	ProjectID int64  `json:"projectId"`
	Status    string `json:"status"`
	Next      string `json:"nextAction"`
}

func RecoveryTargets(ctx context.Context, s models.Server, id int64) ([]RestoreTarget, error) {
	projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	files, err := LocalBackups(s.ID)
	if err != nil {
		return nil, errors.New("Check access to Harbor Backups on this Mac.")
	}
	var targets []RestoreTarget
	for _, p := range projects {
		if id != 0 && p.ID != id {
			continue
		}
		t := RestoreTarget{ID: p.ID, Domain: p.Domain, Engine: "mysql", Binding: models.PlanDigest(s, p, "recovery")}
		if releaseArchive(p) {
			t.Engine = "static"
		} else if p.Settings.V["interactive"] == "postgres" {
			t.Engine = "postgres"
		}
		for _, f := range files {
			if SnapshotProject(f) == p.ID && f.Created.After(t.Snapshot.Created) && !f.Created.After(time.Now()) {
				t.Snapshot = f
			}
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return nil, errors.New("Select a mapped website on this server.")
	}
	return targets, nil
}
func (t RestoreTarget) prerequisite() string {
	switch {
	case t.Snapshot.File == "":
		return "Save a local backup first."
	case !t.Snapshot.Key:
		return "Recover the missing key on this Mac."
	case strings.HasSuffix(t.Snapshot.File, ".tar.gz.age") != (t.Engine == "static"):
		return "Check the snapshot type against the current website."
	}
	return ""
}
func RecoverySummary(s models.Server, targets []RestoreTarget) string {
	lines := []string{s.Name + " · Test the latest local backups in isolation and discard temporary restores. No server changes. Only archived content is tested."}
	for _, t := range targets {
		detail := t.prerequisite()
		if detail == "" {
			detail = fmt.Sprintf("%s · %s · %d bytes", map[string]string{"mysql": "MySQL", "postgres": "PostgreSQL", "static": "Release files"}[t.Engine], t.Snapshot.Created.Local().Format(time.RFC1123), t.Snapshot.Size)
		}
		lines = append(lines, t.Domain+" · "+detail)
	}
	return strings.Join(lines, "\n")
}
func VerifyRecovery(ctx context.Context, s models.Server, id int64, approved []RestoreTarget) ([]RecoveryResult, error) {
	current, err := RecoveryTargets(ctx, s, id)
	if err != nil || models.PlanDigest(s, models.Project{}, current) != models.PlanDigest(s, models.Project{}, approved) {
		return nil, errors.New("Website or snapshot changed. Review recovery again.")
	}
	results := []RecoveryResult{}
	passed := 0
	for i, t := range current {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		Stage(ctx, fmt.Sprintf("Restore %d of %d · %s", i+1, len(current), t.Domain))
		r := RecoveryResult{t.ID, "unavailable", t.prerequisite()}
		if r.Next == "" {
			if err := Reverify(ctx, s.ID, t.Snapshot, t.ID, t.Engine); err != nil {
				r.Status = "failed"
				r.Next = "Check the key, free disk space and local restore tools before retrying."
			} else {
				passed++
				r.Status = "verified"
				r.Next = "Review components outside this archive in recovery coverage."
			}
		}
		results = append(results, r)
		Stage(ctx, t.Domain+" · "+r.Status+" · "+r.Next)
	}
	status := "success"
	if passed < len(results) {
		status = "warning"
	}
	if passed == 0 {
		status = "failed"
	}
	Milestone(ctx, status, fmt.Sprintf("%d of %d local archives verified. Review website recovery for remaining components.", passed, len(results)))
	return results, nil
}
