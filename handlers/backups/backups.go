package backups

import (
	"app/handlers/activity"
	"context"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/commands"
	"app/models"
	"app/services"

	"fmt"
)

func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	rows, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereIn("kind", []string{"backups", "diagnostics"}).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	sites := []models.Resource{}
	for _, p := range projects {
		if _, e := services.BackupReview(r, s, p); e != nil {
			last, err := models.LatestReview(r, p, "database")
			if err != nil {
				return web.Fail(err)
			}
			if p.Kind != "Laravel PHP" || last.State != "verified" {
				continue
			}
		}
		engine := "mysql"
		if p.Settings.V["interactive"] == "postgres" {
			engine = "postgres"
		}
		sites = append(sites, models.Resource{"domain": p.Domain, "engine": engine, "id": fmt.Sprint(p.ID)})
	}
	files, err := services.LocalBackups(s.ID)
	warning := services.BackupWarning(s.ID)
	if err != nil {
		files = []services.LocalBackup{}
		warning = "Cannot read Harbor Backups on this Mac. Check storage and folder access before deploying."
	}
	coverage := []models.Resource{}
	for _, p := range projects {
		coverage = append(coverage, models.Resource{"domain": p.Domain, "id": fmt.Sprint(p.ID)})
	}
	for i := range files {
		files[i].Project = services.SnapshotProject(files[i])
	}
	return inertia.Render("Backups", inertia.Props{"coverage": coverage, "storageWarning": warning, "server": s, "retention": services.BackupRetention(s.ID), "inventory": rows, "files": files, "sites": sites})
}

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	if p.ServerID != s.ID {
		return web.Invalid("backup", "Select a website on this server.")
	}
	return activity.Run(r, s.ID, "Back up "+p.Domain, func(ctx context.Context) (any, error) {
		if _, busy := checking.LoadOrStore(s.ID, true); busy {
			return nil, fmt.Errorf("recovery in progress")
		}
		defer checking.Delete(s.ID)
		if p.Kind == "Laravel PHP" {
			if e := commands.RecheckDatabase(ctx, p); e != nil {
				return map[string]string{"message": "Verify database access for the current and previous releases."}, e
			}
		}
		review, e := services.BackupReview(ctx, s, p)
		if e != nil {
			return map[string]string{"message": e.Error()}, e
		}
		if services.From(ctx).Administrator.Status(s) != "unlocked" {
			return nil, services.ErrLocked
		}
		if _, e = services.ServerDialog(ctx, s, "Save encrypted backup on this Mac?", s.Name+" · "+p.Domain+"\n"+review.DatabaseName+" → ~/Harbor Backups", "approve"); e != nil {
			return map[string]string{"message": "Backup cancelled."}, e
		}
		_, e = services.SaveBackup(ctx, s, p, review.ID)
		if e != nil {
			return map[string]string{"message": e.Error()}, e
		}
		return map[string]string{"message": "Saved and tested a restore on this Mac."}, nil
	})
}

func Update(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Count int `json:"count"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if err = services.SetBackupRetention(r, s.ID, s.Name, form.Count); err != nil {
		return web.Invalid("backup", err.Error())
	}
	return web.Back()
}
