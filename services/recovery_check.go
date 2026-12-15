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
	Capture                 bool
	Source                  models.Resource
	Companion               LocalBackup
	ID                      int64
	Domain, Engine, Binding string
	Snapshot                LocalBackup
}
type RecoveryResult struct {
	Files     string `json:"siteFiles,omitempty"`
	ProjectID int64  `json:"projectId"`
	Status    string `json:"status"`
	Next      string `json:"nextAction"`
}

func RecoveryTargets(ctx context.Context, s models.Server, id int64, capture bool) ([]RestoreTarget, error) {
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
		if capture && t.Engine != "static" {
			t.Capture = true
			t.Source, _ = siteSource(ctx, s, p)
		}
		for _, f := range files {
			if f.SiteFiles {
				if SnapshotProject(f) == p.ID && f.Created.After(t.Companion.Created) && !f.Created.After(time.Now()) {
					t.Companion = f
				}
				continue
			}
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
	lines := []string{s.Name + " · Test the latest local backups in isolation and discard temporary restores. No server changes. Application startup is separate."}
	for _, t := range targets {
		if t.Capture {
			lines = append(lines, "Also read eligible sites from the server with administrator access. Save encrypted copies of release code, uploads, environment including application secrets, and managed job and service definitions on this Mac until manually removed. Keys stay on this Mac. No restored application code runs.")
			break
		}
	}
	for _, t := range targets {
		detail := t.prerequisite()
		if detail == "" {
			detail = fmt.Sprintf("%s · %s · %d bytes", map[string]string{"mysql": "MySQL", "postgres": "PostgreSQL", "static": "Release files"}[t.Engine], t.Snapshot.Created.Local().Format(time.RFC1123), t.Snapshot.Size)
		}
		if t.Capture {
			if t.Source == nil || t.prerequisite() != "" {
				detail += " · File capture unavailable. Check inventory and backup."
			} else {
				detail += " · Save files from " + t.Source["current"] + " and " + t.Source["storage"] + " · Environment: " + t.Source["environment"]
				if t.Source["isolatedStorage"] != "" && t.Source["environment"] == "Missing" {
					detail += " · Include private runtime settings and secrets from bootstrap/cache/config.php"
				}
			}
		} else if t.Companion.File != "" {
			detail += " · Test saved site files from " + t.Companion.Created.Local().Format(time.RFC1123)
		}
		lines = append(lines, t.Domain+" · "+detail)
	}
	return strings.Join(lines, "\n")
}
func VerifyRecovery(ctx context.Context, s models.Server, id int64, approved []RestoreTarget) ([]RecoveryResult, error) {
	capture := false
	for _, t := range approved {
		capture = capture || t.Capture
	}
	if capture && From(ctx).Administrator.Status(s) != "unlocked" {
		return nil, ErrLocked
	}
	server, e := model.Find[models.Server](ctx, s.ID)
	if e != nil {
		return nil, errors.New("Refresh the selected server.")
	}
	current, err := RecoveryTargets(ctx, server, id, capture)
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
		r := RecoveryResult{ProjectID: t.ID, Status: "unavailable", Next: t.prerequisite()}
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
		if t.Capture || t.Companion.File != "" {
			f := t.Companion
			r.Files = "unavailable"
			if t.Capture {
				f = LocalBackup{}
				if r.Status == "verified" && t.Source != nil && ctx.Err() == nil {
					Stage(ctx, "Save encrypted site files · "+t.Domain)
					var e error
					f, e = From(ctx).Administrator.captureSite(ctx, s, t)
					if e != nil {
						r.Files = "failed"
					}
				}
			}
			if f.File != "" && f.Key {
				Stage(ctx, "Reconstruct site files in isolation · "+t.Domain)
				if Reverify(ctx, s.ID, f, t.ID, "static") == nil {
					r.Files = "verified"
				} else {
					r.Files = "failed"
				}
			}
			if r.Files != "verified" && r.Status == "verified" {
				passed--
				r.Status = "review"
				r.Next = "Review the saved site files, access and inventory before another rehearsal."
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
	Milestone(ctx, status, fmt.Sprintf("%d of %d website archive checks passed. Review website recovery for remaining components.", passed, len(results)))
	return results, nil
}
