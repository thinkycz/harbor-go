package deployments

import (
	"app/handlers/activity"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/commands"
	"app/models"
	"app/services"
)

type Request struct {
	RollbackTarget    string `json:"rollbackTarget"`
	SelectedRevision  string `json:"selectedRevision"`
	MigrationReviewed bool   `json:"migrationReviewed"`
	ExpectedRevision  string `json:"expectedRevision"`
	ReviewedAt        string `json:"reviewedAt"`

	Token     string `json:"token"`
	Build     string `json:"build"`
	Migrate   string `json:"migrate"`
	Post      string `json:"post"`
	Health    string `json:"health"`
	Scheme    string `json:"scheme"`
	Static    bool   `json:"static"`
	Instances int    `json:"instances"`
	Confirm   bool   `json:"confirm"`
}

func (form Request) Digest(s models.Server, p models.Project) string {
	form.Confirm = false
	form.MigrationReviewed = false
	return models.PlanDigest(s, p, form)
}

func Store(r *web.Request) *web.Response { return Start(r, false) }
func Start(r *web.Request, rollback bool) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[Request]()
	if err != nil {
		return web.Fail(err)
	}
	if !form.Confirm || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(form.Token) {
		return web.Invalid("confirm", "Review and confirm this operation.")
	}
	if p.Settings.V["trigger"] == "unknown" {
		return web.Invalid("trigger", "Review external deployments in the local mapping first.")
	}
	if p.Settings.V["trigger"] == "active" {
		return web.Invalid("trigger", "Pause the external deploy trigger and update the local mapping first.")
	}
	if strings.HasPrefix(p.Settings.V["workflow"], "blocked-") {
		return web.Invalid("workflow", "Resolve the unsafe Forge workflow and review the local mapping first.")
	}
	if !rollback && (p.Settings.V["trigger"] != "" || form.ExpectedRevision != "") {
		stamp, _ := time.Parse(time.RFC3339Nano, form.ReviewedAt)
		if !stamp.Equal(p.UpdatedAt) || !regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`).MatchString(form.ExpectedRevision) {
			return web.Invalid("expectedRevision", "Refresh the project and preview the intended commit first.")
		}
	}
	if !rollback && form.SelectedRevision != "" {
		if form.ExpectedRevision == "" || !regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`).MatchString(form.SelectedRevision) {
			return web.Invalid("selectedRevision", "Resolve the branch and choose a full commit ID.")
		}
		verified, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).WhereEq("status", "success").WhereEq("revision", form.SelectedRevision).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if !verified {
			return web.Invalid("selectedRevision", "Select a previously verified release from this project.")
		}
	}
	if form.Static && p.Kind != "Next.js" || p.Kind == "Next.js" && p.Settings.V["provision"] != "" && form.Static != (p.Settings.V["static"] == "yes") {
		return web.Invalid("static", "Runtime mode must match the provisioned nginx configuration.")
	}
	if p.Kind == "Unknown" || p.Owner == "root" || p.Domain == "" || p.Repo == "" || p.Branch == "" {
		return web.Invalid("project", "Review the project type, user, repository, branch and domain first.")
	}
	if form.Scheme != "http" && form.Scheme != "https" || !regexp.MustCompile(`^/[a-zA-Z0-9/_.-]*$`).MatchString(form.Health) || form.Instances < 1 || form.Instances > 8 {
		return web.Invalid("health", "Check the health path, scheme and instance count.")
	}
	for _, script := range []string{form.Build, form.Migrate, form.Post} {
		if msg := models.InvalidStep(script); msg != "" {
			return web.Invalid("build", msg)
		}
	}
	if p.Settings.V["workflow"] == "static-release" && (form.Build != "" || form.Migrate != "" || form.Post != "") {
		return web.Invalid("build", "Release-only static sites cannot run hooks. Review the workflow first.")
	}
	if !rollback && strings.TrimSpace(form.Migrate) != "" && !form.MigrationReviewed {
		return web.Invalid("migrate", "Review database compatibility with both releases before deploying.")
	}
	settings := models.Resource{"health": form.Health, "scheme": form.Scheme, "build": form.Build, "migrate": form.Migrate, "post": form.Post, "instances": strconv.Itoa(form.Instances)}
	if !rollback {
		settings["expectedRevision"] = form.ExpectedRevision
		settings["selectedRevision"] = form.SelectedRevision
	}
	if form.Static {
		settings["static"] = "yes"
	}
	review, err := models.LatestReview(r, p, "database")
	if err != nil {
		return web.Fail(err)
	}
	if review.ID != 0 {
		if review.State != "verified" {
			return web.Invalid("project", "Verify database isolation before changing releases.")
		}
		if !rollback {
			s, err := model.Find[models.Server](r, p.ServerID)
			if err != nil {
				return web.Fail(err)
			}
			if review.Scope != models.ReviewScope(s, p) {
				return web.Invalid("project", "Verify database access for the current release.")
			}
			if regexp.MustCompile(`(?i)\bartisan\s+migrate(?:\s|$)`).MatchString(strings.Join([]string{form.Build, form.Migrate, form.Post}, "\n")) {
				return web.Invalid("migrate", "Use Deploy Now to review supported schema additions. Other database changes need a separate migration review.")
			}
		}
		if !services.ProvisionedMySQL(p) {
			settings["runtimeAccount"] = review.Runtime
			settings["runtimeSchema"] = review.DatabaseName
		}
	}
	if !rollback {
		s, err := model.Find[models.Server](r, p.ServerID)
		if err != nil {
			return web.Fail(err)
		}
		plan, err := model.Query[models.OperationPlan]().WhereEq("project_id", p.ID).WhereEq("ticket", form.Token).WhereEq("task", "deploy").OrderByDesc("id").First(r)
		if err != nil || !plan.Valid(r, form.Digest(s, p)) {
			return web.Invalid("confirm", "Deployment preview expired or changed. Resolve the branch again.")
		}
	}
	target := ""
	if rollback {
		previous, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).WhereEq("status", "success").OrderByDesc("id").First(r)
		if err != nil || previous.Previous == "" || path.Dir(previous.Previous) != p.Root+"/releases" {
			return web.Invalid("project", "No verified previous release.")
		}
		if form.RollbackTarget != previous.Previous || form.ReviewedAt != p.UpdatedAt.Format(time.RFC3339Nano) {
			return web.Invalid("confirm", "Rollback target changed. Review the current release again.")
		}
		target = previous.Previous
	}
	id, err := actions.QueueDeployment(r, p, form.Token, settings, target)
	if errors.Is(err, actions.ErrBusy) {
		return web.Invalid("project", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/operations/%d", id))
}

func Quick(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Live      string `json:"liveRevision"`
		Candidate string `json:"candidateRevision"`
		Rollback  bool   `json:"rollback"`
		Target    string `json:"target"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	return activity.Run(r, p.ServerID, "Prepare release · "+p.Domain, func(parent context.Context) (any, error) {
		var err error
		ctx := services.Begin(parent, p.ServerID, 0, "Harbor", "Prepare release · "+p.Domain)
		defer func() {
			if errors.Is(err, services.ErrLocked) {
				services.Milestone(ctx, "warning", "Unlock administrator access to continue")
				return
			}
			services.Finish(ctx, err)
		}()
		services.Stage(ctx, "Checking the release and database mapping")
		var plan actions.ReleasePlan
		if p.Kind == "Laravel PHP" {
			err = commands.RecheckDatabase(ctx, p)
			if err != nil && !errors.Is(err, services.ErrLocked) {
				if !errors.Is(err, actions.ErrBusy) {
					err = actions.DatabaseCheckRequired()
				}
			}
		}
		if err == nil {
			if form.Live != "" || form.Candidate != "" {
				plan, err = actions.PrepareRebuild(ctx, p, form.Live, form.Candidate)
			} else {
				plan, err = actions.PrepareRelease(ctx, p, form.Rollback)
			}
		}
		var id int64
		if err == nil && plan.Target != form.Target {
			err = actions.ReviewChanged()
		}
		if err == nil {
			id, err = actions.RunRelease(ctx, plan, false)
		}
		var rebuild map[string]string
		message := ""
		if err != nil {
			problem := actions.ReleaseProblem(err)
			problem.Record(ctx)
			message = problem.Error()
			if problem.Rewritten() && !form.Rollback {
				rebuild = map[string]string{"liveRevision": problem.Previous, "candidateRevision": problem.Revision}
			}
		}
		return map[string]any{"rebuild": rebuild, "operationId": id, "message": message, "locked": errors.Is(err, services.ErrLocked)}, err
	})
}
