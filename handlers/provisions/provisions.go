package provisions

import (
	"app/handlers/activity"
	"app/services"
	"context"
	"encoding/json"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"os"
	"strings"

	"app/actions"
	"app/models"
)

type request struct {
	Phase   string      `json:"phase"`
	ID      int64       `json:"id"`
	Spec    models.Plan `json:"spec"`
	Confirm bool        `json:"confirm"`
	Path    string      `json:"path"`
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
		var pin actions.GitHost
		spec := form.Spec
		if form.ID != 0 {
			draft, err := model.Query[models.Provision]().WhereEq("server_id", server.ID).Find(ctx, form.ID)
			if err != nil {
				return nil, err
			}
			spec = draft.Spec.V
		}
		if spec.Profile != "" && form.ID == 0 {
			d, e := actions.DetectSelected(ctx, form.Path, server, spec.Domain, spec.Environment, spec.PHP, spec.Profile)
			if e != nil || d.CompatibilityStatus() != "ready" || d.Spec.Revision != spec.Revision || d.Spec.Repo != spec.Repo || d.Spec.Branch != spec.Branch || d.Spec.Health != spec.Health || d.Spec.WorkerScript != spec.WorkerScript || d.Spec.SchedulerScript != spec.SchedulerScript || d.Spec.InvoiceBackup != spec.InvoiceBackup || d.Spec.Node != spec.Node {
				return actions.Preparation{Message: "Review checkout, production profile and software again."}, nil
			}
		}
		if form.Phase != "check" && (os.Getenv("HARBOR_DESKTOP") == "1" || spec.Mailpit || spec.Meilisearch || spec.Environment != "") {
			spec.Repo = actions.Repository(spec.Repo)
			if !actions.ValidSite(spec) || spec.ServerID != server.ID {
				return actions.Preparation{Message: "Check website configuration."}, nil
			}
			review, _ := json.MarshalIndent(spec, "", "  ")
			title := "Prepare deploy key"
			if form.Phase == "prepare" {
				pin = actions.TrustedGitHost(ctx, spec.Repo)
				review = append(review, pin.Review()...)
			}
			if form.Phase == "finish" {
				title = "Configure website and run first deployment including migrations"
			}
			if _, err := services.ServerDialog(ctx, server, title+" · "+server.Name, string(review)+actions.ServiceInstallReview(spec), "approve"); err != nil {
				return nil, err
			}
		}
		res, e := actions.ProvisionPinned(ctx, server, spec, form.ID, form.Phase, "", pin)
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
		Path        string `json:"path"`
		Environment string `json:"environment"`
		PHP         string `json:"php"`
		Profile     string `json:"profile"`
		Automatic   bool   `json:"automatic"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	var d actions.Detection
	if form.Automatic {
		d, err = actions.DetectDefaults(r, form.Path, s, "")
	} else {
		d, err = actions.DetectSelected(r, form.Path, s, "", form.Environment, form.PHP, form.Profile)
	}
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
		if _, err := services.ServerDialog(ctx, s, "Create "+p.Domain+" on "+s.Name, p.Repo+" · "+p.Branch+" · "+d.Revision+"\nCreate the Linux user "+p.Owner+", PostgreSQL database, web service, worker, scheduler and HTTPS binding. Run initial migrations and configure local HTTPS, service and certificate renewal monitoring.", "approve"); err != nil {
			return nil, err
		}
		id, err := actions.QueueGoSite(ctx, s, p, form.Path, d.Revision, false)
		if err != nil {
			return nil, err
		}
		return map[string]int64{"operationId": id}, nil
	})
}
