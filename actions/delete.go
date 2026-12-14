package actions

import (
	"context"
	_ "embed"
	"regexp"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

//go:embed remote/delete.py
var deleteScript string

type Deletion struct {
	Action   string `json:"action"`
	Revision string `json:"revision"`
	Confirm  string `json:"confirm"`
}

func DeleteProject(ctx context.Context, p models.Project, f Deletion) (Result, error) {
	execute := f.Action == "delete"
	if !execute && f.Action != "preview" || execute && (p.Name == "" || f.Confirm != p.Name || !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(f.Revision)) {
		return Result{Message: "Review the current plan and type the exact project name."}, nil
	}
	token := p.Settings.V["provision"]
	if !regexp.MustCompile("^[0-9a-f]{32}$").MatchString(token) || p.Links.V["nginx:"+p.Domain] != "exclusive" {
		return Result{Message: "Server deletion requires a Harbor provisioning record and exclusive ownership. You can still remove the local mapping."}, nil
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", p.ServerID).Get(ctx)
	if err != nil {
		return Result{}, err
	}
	for _, other := range projects {
		if other.ID == p.ID {
			continue
		}
		if other.Owner == p.Owner || other.Domain == p.Domain || strings.HasPrefix(other.Root+"/", p.Root+"/") || strings.HasPrefix(p.Root+"/", other.Root+"/") || other.Links.V["nginx:"+p.Domain] != "" {
			return Result{Message: "Another project shares this account, path or site."}, nil
		}
	}
	if busy, err := Busy(ctx, p.ID); err != nil {
		return Result{}, err
	} else if busy {
		return Result{Message: ErrBusy.Error()}, nil
	}
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return Result{}, err
	}
	now := date.Now(ctx)
	op := models.Operation{ServerID: s.ID, Target: p.Name, Kind: "Delete from server", Status: "running", StartedAt: &now}
	if execute {
		if err := model.Create(ctx, &op); err != nil {
			return Result{}, err
		}
	}
	var res Result
	if err := privileged(ctx, s, deleteScript, map[string]any{"project": p, "form": f}, &res); err != nil {
		res = Result{Message: "Outcome unknown. Inspect the site and recovery directory before retrying."}
		op.Status = "unknown"
	}
	if !execute {
		return res, nil
	}
	end := date.Now(ctx)
	op.FinishedAt = &end
	if res.OK {
		op.Status = "success"
	} else if op.Status != "unknown" {
		op.Status = "failed"
	}
	op.Summary = res.Message
	res.OperationID = op.ID
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Save(ctx, &op); err != nil {
			return err
		}
		if res.OK {
			if err := model.Delete(ctx, &p); err != nil {
				return err
			}
		}
		_, err := QueueScan(ctx, s)
		return err
	})
	return res, err
}
