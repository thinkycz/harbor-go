package backups

import (
	"app/commands"
	"app/models"
	"app/services"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"
)

var checking sync.Map

func Check(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		IncludeSiteFiles bool   `json:"includeSiteFiles"`
		Latest           bool   `json:"latest"`
		ProjectID        int64  `json:"projectId"`
		File             string `json:"file"`
		All              bool   `json:"all"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Latest {
		if form.File != "" || form.All || form.ProjectID < 0 {
			return web.Abort(422)
		}
		targets, err := services.RecoveryTargets(r, s, form.ProjectID, form.IncludeSiteFiles)
		if err != nil {
			return web.Invalid("backup", err.Error())
		}
		release, ok := services.ReserveServer(s.ID)
		if !ok {
			return web.Abort(409)
		}
		if _, busy := checking.LoadOrStore(s.ID, true); busy {
			release()
			return web.Abort(409)
		}
		started := make(chan string, 1)
		r.Background(func(parent context.Context) error {
			defer release()
			defer checking.Delete(s.ID)
			ctx, cancel := context.WithTimeout(parent, 90*time.Minute)
			defer cancel()
			ctx = services.Begin(ctx, s.ID, 0, "Harbor", "Verify recovery · "+s.Name)
			started <- services.ActivityID(ctx)
			if _, e := services.ServerDialog(ctx, s, "Verify recovery", services.RecoverySummary(s, targets), "approve"); e != nil {
				services.Milestone(ctx, "cancelled", "Recovery cancelled. No restore started.")
				return nil
			}
			_, err := services.VerifyRecovery(ctx, s, form.ProjectID, targets)
			services.Finish(ctx, err)
			return nil
		})
		select {
		case id := <-started:
			return web.JSON(map[string]string{"task": id})
		case <-time.After(5 * time.Second):
			return web.Abort(503)
		}
	}
	if form.IncludeSiteFiles || form.ProjectID != 0 || form.All == (form.File != "") {
		return web.Abort(422)
	}
	files, err := services.LocalBackups(s.ID)
	if err != nil {
		return web.Fail(err)
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	names := []string{}
	for _, p := range projects {
		names = append(names, p.Domain)
	}
	title := "Verify local backup"
	detail := "Test an isolated restore on this Mac. The temporary restore will be discarded."
	if form.All {
		if services.From(r).Administrator.Status(s) != "unlocked" {
			return web.Abort(403)
		}
		title = "Check recovery · " + s.Name
		detail = fmt.Sprintf("Test %d existing snapshots, then export and restore-test one new encrypted backup per eligible site on this Mac. No production writes or pruning.\n\n%s", len(files), strings.Join(names, ", "))
	}
	if _, busy := checking.LoadOrStore(s.ID, true); busy {
		return web.Abort(409)
	}
	started := make(chan string, 1)
	r.Background(func(parent context.Context) error {
		defer checking.Delete(s.ID)
		ctx, cancel := context.WithTimeout(parent, 90*time.Minute)
		defer cancel()
		ctx = services.Begin(ctx, s.ID, 0, "Harbor", title)
		started <- services.ActivityID(ctx)
		defer services.Milestone(ctx, "failed", "Recovery interrupted. Check the verified snapshots before retrying.")
		if _, e := services.ServerDialog(ctx, s, title, detail, "approve"); e != nil {
			services.Milestone(ctx, "cancelled", "Review cancelled or expired. No backups were started.")
			return nil
		}
		checkSnapshots(ctx, s, projects, files, form.File, form.All)
		return nil
	})
	select {
	case id := <-started:
		return web.JSON(map[string]string{"task": id})
	case <-time.After(5 * time.Second):
		return web.Abort(503)
	}
}

func checkSnapshots(ctx context.Context, s models.Server, projects []models.Project, files []services.LocalBackup, file string, all bool) {
	var failed []string
	passed := 0
	for _, f := range files {
		if !all && f.File != file {
			continue
		}
		ok := false
		for _, p := range projects {
			if services.SnapshotProject(f) != p.ID {
				continue
			}
			engine := "mysql"
			if strings.HasSuffix(f.File, ".tar.gz.age") {
				engine = "static"
			} else if p.Settings.V["interactive"] == "postgres" {
				engine = "postgres"
			}
			services.Stage(ctx, "Verify existing snapshot · "+p.Domain)
			ok = services.Reverify(ctx, s.ID, f, p.ID, engine) == nil
			break
		}
		if ok {
			passed++
		} else {
			failed = append(failed, "snapshot from "+f.Created.Format("2006-01-02 15:04"))
		}
	}
	if all {
		for i, p := range projects {
			if services.From(ctx).Administrator.Status(s) != "unlocked" {
				services.Milestone(ctx, "failed", fmt.Sprintf("%d restore tests passed. Administrator access unavailable. Unlock before resuming at %s.", passed, p.Domain))
				return
			}
			if ctx.Err() != nil {
				services.Finish(ctx, ctx.Err())
				return
			}
			services.Stage(ctx, fmt.Sprintf("Website %d of %d · %s", i+1, len(projects), p.Domain))
			if p.Kind == "Laravel PHP" && commands.RecheckDatabase(ctx, p) != nil {
				failed = append(failed, p.Domain+" (review database access)")
				continue
			}
			review, e := services.BackupReview(ctx, s, p)
			if e != nil {
				failed = append(failed, p.Domain+" (review mapping)")
				continue
			}
			if _, e = services.SaveBackup(ctx, s, p, review.ID); e != nil {
				if errors.Is(e, services.ErrLocked) {
					services.Milestone(ctx, "failed", "Unlock administrator access and retry "+p.Domain)
					return
				}
				failed = append(failed, p.Domain+" (check access, storage and restore tools)")
				continue
			}
			passed++
		}
	}
	message := fmt.Sprintf("%d restore tests passed.", passed)
	status := "success"
	if len(failed) > 0 {
		status = "warning"
		message += " Check " + strings.Join(failed, ", ")
	} else if passed == 0 {
		status = "failed"
		message = "No matching backups found. Refresh the list."
	}
	services.Milestone(ctx, status, message)
	services.Notify(message)
}
