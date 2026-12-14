package provisions

import (
	"app/handlers/activity"
	"app/services"
	"context"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"strings"

	"app/actions"
	"app/models"
)

type request struct {
	Phase   string      `json:"phase"`
	ID      int64       `json:"id"`
	Spec    models.Plan `json:"spec"`
	Confirm bool        `json:"confirm"`
}

func Store(r *web.Request) *web.Response {
	server, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[request]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Phase != "check" && !form.Confirm {
		return web.Abort(422)
	}
	return activity.Run(r, server.ID, "Website setup · "+server.Name, func(ctx context.Context) (any, error) {
		services.Stage(ctx, "Checking saved setup and completed steps")
		res, e := actions.Provision(ctx, server, form.Spec, form.ID, form.Phase)
		if e != nil {
			return nil, e
		}
		if !res.OK {
			services.Milestone(ctx, "warning", "Setup unconfirmed. Verify the website in Add Website before resuming.")
		}
		return res, nil
	})
}

func Detect(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Path string `json:"path"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	d, err := actions.Detect(form.Path, s.ID, "")
	if err != nil {
		return web.Abort(422)
	}
	return web.JSON(d).WithHeader("Cache-Control", "no-store")
}

func Postgres(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Path string      `json:"path"`
		Spec models.Plan `json:"spec"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	p := form.Spec
	d, err := actions.Detect(form.Path, s.ID, p.Domain)
	if err != nil || d.Spec.Repo != p.Repo || d.Spec.Branch != p.Branch || !strings.HasPrefix(d.Spec.Kind, "Laravel Go") {
		return web.Abort(422)
	}
	return activity.Run(r, s.ID, "Website setup · "+p.Domain, func(ctx context.Context) (any, error) {
		if _, err := services.Dialog(ctx, "Create "+p.Domain+" on "+s.Name, p.Repo+" · "+p.Branch+" · "+d.Revision+"\nCreate the Linux user "+p.Owner+", PostgreSQL database, web service, worker, scheduler and HTTPS binding. Run initial migrations.", "approve"); err != nil {
			return nil, err
		}
		id, err := actions.QueueGoSite(ctx, s, p, form.Path, d.Revision, false)
		if err != nil {
			return nil, err
		}
		return map[string]int64{"operationId": id}, nil
	})
}
