package actions

import (
	"app/services"
	"context"
	_ "embed"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

//go:embed remote/manage.py
var management string

type Change struct {
	Kind      string `json:"kind"`
	Action    string `json:"action"`
	Name      string `json:"name"`
	Account   string `json:"account"`
	Value     string `json:"value"`
	Revision  string `json:"revision"`
	Confirm   string `json:"confirm"`
	ProjectID int64  `json:"projectId"`
}
type Result struct {
	Warning     bool     `json:"warning,omitempty"`
	Entry       string   `json:"entry,omitempty"`
	Units       []string `json:"units,omitempty"`
	OK          bool     `json:"ok"`
	Message     string   `json:"message"`
	Value       string   `json:"value,omitempty"`
	Text        string   `json:"text,omitempty"`
	Revision    string   `json:"revision,omitempty"`
	OperationID int64    `json:"operationId,omitempty"`
}

var allowed = map[string]string{
	"systemd": "start stop restart", "supervisor": "start stop restart preview convert",
	"nginx": "enable disable reload test view", "certificates": "issue renew delete",
	"cron": "view disable enable delete", "rootCron": "view disable enable delete", "projectCron": "view disable enable delete",
	"mysql": "create grant revoke delete", "postgresql": "create grant revoke delete",
}

func ResourceActions() map[string][]string {
	byKind := make(map[string][]string, len(allowed))
	for kind, choices := range allowed {
		byKind[kind] = strings.Fields(choices)
	}
	return byKind
}

func Manage(ctx context.Context, s models.Server, f Change) (Result, error) {
	invalid := func(msg string) (Result, error) { return Result{Message: msg}, nil }
	if !slices.Contains(strings.Fields(allowed[f.Kind]), f.Action) || len(f.Value) > 360000 {
		return invalid("Unsupported action.")
	}
	read := f.Action == "view" || f.Action == "preview" || f.Action == "test"
	if !read && (f.Confirm == "" || f.Confirm != f.Name && !(f.Name == "" && f.Confirm == s.Name)) {
		return invalid("Confirm the exact target.")
	}
	cron := f.Kind == "cron" || f.Kind == "rootCron" || f.Kind == "projectCron"
	var p *models.Project
	if f.ProjectID != 0 {
		project, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, f.ProjectID)
		if err != nil {
			return Result{}, err
		}
		p = &project
		if p.Links.V[f.Kind+":"+f.Name] != "exclusive" {
			return invalid("This resource is not exclusive to the project.")
		}
		if busy, err := Busy(ctx, p.ID); err != nil {
			return Result{}, err
		} else if busy && !read {
			return invalid("Deployment pending.")
		}
	}
	if f.Action == "issue" || f.Action == "create" {
		// New resources have no observation yet.
	} else {
		row, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", f.Kind).First(ctx)
		if err != nil {
			return Result{}, err
		}
		index := slices.IndexFunc(row.Items.V, func(i models.Resource) bool { return i["name"] == f.Name })
		if row.Issue != "" || row.CheckedAt == nil || date.Now(ctx).Sub(*row.CheckedAt) > 30*time.Minute || index < 0 {
			return invalid("Scan again and review this resource.")
		}
		if f.Kind == "certificates" && !strings.HasPrefix(row.Items.V[index]["renewal"], "Certbot ") {
			return invalid("Verify certificate renewal ownership before using Certbot.")
		}
	}
	if (f.Kind == "systemd" || f.Kind == "supervisor") && p == nil {
		return invalid("Link this process to its project first.")
	}
	siteChange := f.Kind == "nginx" && !read
	if siteChange || f.Action == "delete" || (cron && !read) {
		projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if err != nil {
			return Result{}, err
		}
		for _, pr := range projects {
			if pr.Links.V[f.Kind+":"+f.Name] != "" && !((cron || siteChange) && pr.ID == f.ProjectID) {
				if siteChange {
					return invalid("Use the owning project to change this site. Review shared mappings first.")
				}
				return invalid("Resource still linked to a project.")
			}
		}
	}
	now := date.Now(ctx)
	op := models.Operation{ServerID: s.ID, Target: s.Name + " · " + f.Name, Kind: f.Kind + " " + f.Action, Status: "running", StartedAt: &now}
	if !read {
		if err := model.Create(ctx, &op); err != nil {
			return Result{}, err
		}
	}
	services.LinkOperation(ctx, op.ID)
	services.Stage(ctx, "Running reviewed "+f.Kind+" action · "+f.Action)
	var res Result
	if err := privileged(ctx, s, mysqlHelper+"\n"+ownership+"\n"+management, map[string]any{"form": f, "user": s.RemoteUser, "project": p}, &res); err != nil {
		res = Result{Message: "No verified response. Check permissions and remote state before retrying."}
		op.Status = "unknown"
	}
	if !read {
		end := date.Now(ctx)
		op.FinishedAt = &end
		if res.Warning {
			op.Status = "warning"
		} else if res.OK {
			op.Status = "success"
		} else if op.Status != "unknown" {
			op.Status = "failed"
		}
		op.Summary = res.Message
		op.Steps = db.NewJSON([]models.Step{{Name: op.Kind, Status: op.Status, At: end, Detail: op.Summary}})
		if err := model.Save(ctx, &op); err != nil {
			return Result{}, err
		}
		res.OperationID = op.ID
		if res.OK {
			if cron && p != nil {
				if p.Links.V == nil {
					p.Links.V = map[string]string{}
				}
				delete(p.Links.V, f.Kind+":"+f.Name)
				if res.Entry != "" {
					p.Links.V[f.Kind+":"+res.Entry] = "exclusive"
				}
				if err := model.Save(ctx, p); err != nil {
					return Result{}, err
				}
			}
			if f.Action == "convert" && p != nil {
				delete(p.Links.V, f.Kind+":"+f.Name)
				for _, unit := range res.Units {
					p.Links.V["systemd:"+unit] = "exclusive"
				}
				if err := model.Save(ctx, p); err != nil {
					return Result{}, err
				}
			}
			_, err := QueueScan(ctx, s)
			return res, err
		}
	}
	return res, nil
}
