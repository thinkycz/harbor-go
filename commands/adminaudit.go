package commands

import (
	"context"
	"errors"
	"flag"
	"strings"

	"app/models"
	"app/services"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type AdminAudit struct{ server int64 }

func (*AdminAudit) Name() string { return "server:audit" }
func (*AdminAudit) Description() string {
	return "Run a read-only sudo audit over the saved SSH connection from a terminal"
}
func (a *AdminAudit) Flags(f *flag.FlagSet) { f.Int64Var(&a.server, "server", 0, "Saved server ID") }
func (a *AdminAudit) Run(ctx context.Context, c *console.Console) error {
	if a.server < 1 {
		return errors.New("select a saved server with --server=ID")
	}
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	c.Line("Read-only administrator audit · " + s.Name + " · " + s.RemoteUser + "@" + s.Host)
	rows, err := services.AdminAudit(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath})
	return recordJob(ctx, s, "Administrator audit", rows, err)
}

func recordJob(ctx context.Context, s models.Server, kind string, rows []models.Resource, result error) error {
	now := date.Now(ctx)
	steps := []models.Step{}
	for _, row := range rows {
		steps = append(steps, models.Step{Name: row["name"], Status: "checked", Detail: row["detail"], At: now})
	}
	op := models.Operation{ServerID: s.ID, Kind: kind, Target: s.RemoteUser, Status: "success", Summary: "Completed", Steps: db.NewJSON(steps), FinishedAt: &now}
	if result != nil {
		op.Status = "failed"
		op.Summary = "Operation did not confirm success. Check the server before retrying."
		var stage services.DatabaseStage
		if errors.As(result, &stage) && stage.Valid() {
			op.Summary = stage.Error()
			op.Steps = db.NewJSON([]models.Step{{Name: "Database check · " + strings.ReplaceAll(string(stage), "_", " "), Status: "failed", Detail: op.Summary, At: now}})
		}
	}
	if err := model.Create(ctx, &op); err != nil {
		return errors.Join(result, err)
	}
	if strings.HasPrefix(kind, "Admin ") {
		services.Notify(kind + " · " + op.Status)
	}
	return result
}

type Continuity struct {
	server        int64
	job, snapshot string
}

func (*Continuity) Name() string { return "server:continuity" }
func (*Continuity) Description() string {
	return "Run a configured backup, monitor or file verification job with interactive sudo"
}
func (a *Continuity) Flags(f *flag.FlagSet) {
	f.Int64Var(&a.server, "server", 0, "Saved server ID")
	f.StringVar(&a.job, "job", "", "backup, monitor or verify")
	f.StringVar(&a.snapshot, "snapshot", "", "Full snapshot ID for file verification")
}
func (a *Continuity) Run(ctx context.Context, c *console.Console) error {
	if a.server < 1 {
		return errors.New("select a saved server with --server=ID")
	}
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	c.Line("Continuity job · " + s.Name + " · " + s.RemoteUser + "@" + s.Host)
	if a.job != "monitor" && a.job != "backup" && a.job != "verify" {
		return errors.New("unknown job")
	}
	err = services.ContinuityJob(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.Username, KeyPath: s.KeyPath}, a.job, a.snapshot)
	return recordJob(ctx, s, "Terminal "+a.job, nil, err)
}
