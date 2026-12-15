package actions

import (
	"app/models"
	"app/services"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"maps"
	"path"
	"regexp"
	"strings"
)

type ReleasePlan struct {
	Initial                                                              bool
	Live, Blueprint, NewSchema, SwitchSchema, SwitchRevision, StoragePin string
	ProjectID                                                            int64
	Revision, Target, Scope, Migrations                                  string
}

var shaPattern = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

func PrepareRelease(ctx context.Context, p models.Project, rollback bool) (ReleasePlan, error) {
	plan := ReleasePlan{ProjectID: p.ID}
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return plan, err
	}
	services.Stage(ctx, "Verify website settings and deployment history")
	cfg := p.Settings.V
	pg := cfg["interactive"] == "postgres"
	if p.Owner == "" || p.Owner == "root" || p.Domain == "" || p.Branch == "" || p.Repo == "" || strings.HasPrefix(cfg["workflow"], "blocked-") || !(cfg["trigger"] == "paused" || cfg["trigger"] == "none" || cfg["trigger"] == "" && (pg || cfg["provision"] != "")) {
		return plan, checkFailure("mapping")
	}
	if busy, e := Busy(ctx, p.ID); e != nil || busy {
		return plan, ErrBusy
	}
	last, e := model.Query[models.Deployment]().WhereEq("project_id", p.ID).WhereEq("status", "success").OrderByDesc("id").First(ctx)
	if e != nil && !db.IsNotFound(e) {
		return plan, e
	}
	if rollback {
		if last.Previous == "" || path.Dir(last.Previous) != p.Root+"/releases" {
			return plan, checkFailure("rollback")
		}
		plan.Target = last.Previous
	}
	services.Stage(ctx, "Verify repository access and pin the revision")
	if pg {
		if !rollback && cfg["current"] == "" && last.ID == 0 {
			prior, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
			if err != nil && !db.IsNotFound(err) {
				return plan, err
			}
			plan.Initial = prior.Status == "failed" && prior.Settings.V["initial"] == "yes"
		}
		plan.Revision, err = services.CheckoutRevision(ctx, p)
		if err != nil {
			return plan, checkFailure("checkout")
		}
	} else {
		if !rollback {
			for _, key := range []string{"build", "post", "migrate"} {
				if models.InvalidStep(cfg[key]) != "" || cfg["migrate"] != "" && !(cfg["provision"] != "" && (cfg["migrate"] == "./app migrate --force" || cfg["migrate"] == "php"+cfg["php"]+" artisan migrate --force")) || last.ID == 0 || cfg[key] != last.Settings.V[key] || cfg["workflow"] == "static-release" && cfg[key] != "" {
					return plan, checkFailure("workflow")
				}
			}
			if cfg["current"] != last.Candidate || cfg["current"] == "" {
				return plan, checkFailure("live_revision")
			}
			plan.Revision, err = Inspect(ctx, p, "revision")
			if err != nil {
				return plan, checkFailure("repository")
			}
			plan.Revision = strings.TrimSpace(plan.Revision)
		} else {
			plan.Revision = last.Revision
		}
	}
	if !shaPattern.MatchString(plan.Revision) {
		return plan, checkFailure("repository")
	}
	review, err := models.LatestReview(ctx, p, "database")
	if err != nil {
		return plan, err
	}
	if !rollback && cfg["current"] != "" {
		if _, err := services.BackupReview(ctx, s, p); err != nil {
			return plan, DatabaseCheckRequired()
		}
	}
	if review.ID != 0 && (review.State != "verified" || review.Scope != models.ReviewScope(s, p)) {
		return plan, checkFailure("database")
	}
	if !rollback && review.ID != 0 && p.Kind == "Laravel PHP" && p.Owner == s.RemoteUser && plan.Revision != last.Revision {
		services.Stage(ctx, "Verify migration history and review new schema changes")
		plan.Scope = models.PlanDigest(s, p, []any{"rebuild", review.ID, last.ID, review.DatabaseName, review.Runtime})
		plan.Migrations, err = previewSchema(ctx, s, p, last.Revision, plan.Revision)
		if err != nil {
			return plan, err
		}
		if plan.Migrations != "" && (cfg["migrate"] != "" || plan.MigrationSummary() == "") {
			return plan, ErrMigrationReview
		}
	}
	if rollback && last.Settings.V["sourceSchema"] != "" && last.Settings.V["sourceSchema"] != review.DatabaseName {
		if cfg["current"] != last.Candidate || review.ID == 0 || !shaPattern.MatchString(last.Settings.V["sourceRevision"]) {
			return plan, ReviewChanged()
		}
		plan.SwitchSchema = last.Settings.V["sourceSchema"]
		plan.SwitchRevision = last.Settings.V["sourceRevision"]
		plan.Live = last.Revision
		if cfg["rebuildSchema"] == review.DatabaseName && cfg["rebuildSchema"] != "" {
			if runtimeFor(p.Root, review.DatabaseName) != review.Runtime {
				return plan, DatabaseCheckRequired()
			}
			plan.StoragePin, err = verifyRollbackStorage(ctx, s, p, last, plan)
			if err != nil {
				return plan, err
			}
		}
	}
	plan.Scope = models.PlanDigest(s, p, []any{plan.Migrations, plan.Revision, plan.Target, review.ID, last.ID, plan.StoragePin})
	return plan, nil
}

func RunRelease(ctx context.Context, plan ReleasePlan, agent bool) (int64, error) {
	p, err := model.Find[models.Project](ctx, plan.ProjectID)
	if err != nil {
		return 0, err
	}
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return 0, err
	}
	var current ReleasePlan
	if plan.NewSchema != "" {
		current, err = PrepareRebuild(ctx, p, plan.Live, plan.Revision)
	} else {
		current, err = PrepareRelease(ctx, p, plan.Target != "")
	}
	if err != nil {
		return 0, err
	}
	if current != plan || plan.Scope == "" {
		return 0, ReviewChanged()
	}
	settings := maps.Clone(p.Settings.V)
	delete(settings, "initial")
	if plan.Initial {
		settings["initial"] = "yes"
	}
	delete(settings, "execution")
	delete(settings, "storagePin")
	delete(settings, "migrationReview")
	if plan.Migrations != "" {
		if !agent {
			if _, err := services.ServerDialog(ctx, s, "Deploy and update "+p.Domain+"?", s.Name+" · "+p.Branch+" · "+plan.Revision+plan.MigrationSummary(), "approve"); err != nil {
				return 0, err
			}
		}
		settings["migrationReview"] = plan.Migrations
	}
	if p.Settings.V["interactive"] != "postgres" && settings["provision"] != "" {
		settings["migrate"] = ""
	}
	settings["approvedScope"] = models.PlanDigest(s, p, "release")
	settings["expectedRevision"] = plan.Revision
	settings["selectedRevision"] = ""
	settings["initiator"] = "Harbor"
	if agent {
		settings["initiator"] = "Codex"
	}
	if (plan.SwitchSummary() != "" || settings["rebuildSchema"] != "" || plan.Migrations != "" || !ownerRelease(p, s)) && services.From(ctx).Administrator.Status(s) != "unlocked" {
		return 0, services.ErrLocked
	}
	review, err := models.LatestReview(ctx, p, "database")
	if err != nil {
		return 0, err
	}
	if review.ID != 0 {
		if !services.ProvisionedMySQL(p) {
			settings["runtimeAccount"] = review.Runtime
			settings["runtimeSchema"] = review.DatabaseName
		}
	}
	if plan.SwitchSummary() != "" {
		if review.ID == 0 || runtimeFor(p.Root, review.DatabaseName) != review.Runtime {
			return 0, DatabaseCheckRequired()
		}
		if !agent {
			if _, err := services.ServerDialog(ctx, s, "Switch release and database for "+p.Domain+"?", s.Name+" · "+plan.Revision+plan.SwitchSummary(), "approve"); err != nil {
				return 0, err
			}
		}
		settings["sourceSchema"] = review.DatabaseName
		settings["sourceRevision"] = plan.Live
		settings["switchSchema"] = plan.SwitchSchema
		settings["switchRevision"] = plan.SwitchRevision
		if plan.StoragePin != "" {
			settings["storagePin"] = plan.StoragePin
		}
		if plan.NewSchema != "" {
			settings["blueprint"] = plan.Blueprint
			settings["switchSchema"] = plan.NewSchema
			settings["legacyAnchor"] = p.Settings.V["current"]
			settings["rebuildSchema"] = plan.NewSchema
		}
	}
	token := make([]byte, 16)
	rand.Read(token)
	return QueueDeployment(ctx, p, hex.EncodeToString(token), settings, plan.Target)
}

func runPostgres(ctx context.Context, s models.Server, p models.Project, job models.Deployment, initial bool) outcome {
	rev := job.Settings.V["expectedRevision"]
	target := job.Settings.V["rollback"]
	text, err := services.From(ctx).Administrator.Release(ctx, s, p, rev, target, initial)
	if errors.Is(err, services.ErrLocked) {
		return outcome{Status: "failed", Summary: "Unlock administrator access and retry."}
	}
	match := regexp.MustCompile("(?m)^Serving " + regexp.QuoteMeta(p.Domain) + " ([0-9]+-([a-f0-9]{12}))$").FindStringSubmatch(text)
	prior := regexp.MustCompile("(?m)^Prior ([0-9]+-[a-f0-9]{12}|-)$").FindStringSubmatch(text)
	if err != nil || len(match) != 3 || len(prior) != 2 {
		return outcome{Status: "unknown", Summary: "Check the live Go release, migrations and service health before retrying."}
	}
	root := p.Root + "/releases/"
	previous := ""
	if prior[1] != "-" {
		previous = root + prior[1]
	}
	if target != "" {
		rev = match[2]
	}
	steps := []models.Step{}
	if strings.Contains(text, "Overlapping web handoff verified") {
		steps = append(steps, models.Step{Name: "Switch traffic and drain nginx connections", Status: "success"})
	}
	steps = append(steps, models.Step{Name: "Verify HTTPS", Status: "success"})
	summary := "Go release active. HTTPS and application health verified."
	if target == "" {
		if strings.Contains(text, "HARBOR FOLLOW-UP REQUIRED monitoring") || !strings.Contains(text, "Monitoring verified") {
			summary += " Review monitoring and certificate enrollment."
			steps = append(steps, models.Step{Name: "Set up monitoring", Status: "warning", Detail: "Check certificate enrollment, local monitoring and active incidents."})
		} else {
			steps = append(steps, models.Step{Name: "Set up monitoring", Status: "success"})
		}
	}
	if strings.Contains(text, "Retention verified") {
		steps = append(steps, models.Step{Name: "Keep three releases", Status: "success"})
	} else if strings.Contains(text, "HARBOR FOLLOW-UP REQUIRED retention") {
		steps = append(steps, models.Step{Name: "Review retained releases and shared files", Status: "warning"})
	}
	return outcome{Status: "success", Summary: summary, Steps: steps, Revision: rev, Candidate: root + match[1], Previous: previous}
}
