package actions

import (
	"app/ops"
	"app/services"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"maps"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

//go:embed remote/dispatch.py
var dispatch string

//go:embed remote/rebuild.py
var rebuildRunner string

//go:embed remote/release.py
var releaseBody string

var runner = ops.EnrollmentScript + ops.DeploymentMonitoring + productionScript + "\n" + launchReview + "\n" + releaseBody

type outcome struct {
	Status    string        `json:"status"`
	Summary   string        `json:"summary"`
	Candidate string        `json:"candidate"`
	Previous  string        `json:"previous"`
	Revision  string        `json:"revision"`
	Steps     []models.Step `json:"steps"`
}

var ErrBusy = errors.New("An operation is already in progress. Review its status before continuing.")
var outstanding = []string{"queued", "running", "unknown"}

func Busy(ctx context.Context, id int64) (bool, error) {
	return model.Query[models.Deployment]().WhereEq("project_id", id).WhereIn("status", outstanding).Exists(ctx)
}

func ownerRelease(p models.Project, s models.Server) bool {
	if p.Owner == "" || p.Owner == "root" || p.Owner != s.RemoteUser || p.Settings.V["provision"] != "" || p.Settings.V["current"] == "" {
		return false
	}
	workflow := p.Settings.V["workflow"]
	static := p.Kind == "Static site" && workflow == "static-release"
	php := p.Kind == "Laravel PHP" && (workflow == "php-assets-first" || workflow == "php-assets-last")
	if !static && !php {
		return false
	}
	for key, scope := range p.Links.V {
		if strings.HasPrefix(key, "systemd:") || strings.HasPrefix(key, "supervisor:") && (!php || scope != "exclusive" || strings.Count(key, ":") != 2) {
			return false
		}
	}
	return true
}

func QueueDeployment(ctx context.Context, p models.Project, token string, settings models.Resource, rollback string) (int64, error) {
	if p.Settings.V["legacyAnchor"] != "" && settings["initiator"] == "" {
		return 0, errors.New("Use Deploy Now to preserve this release’s isolated database and storage.")
	}
	if p.Settings.V["interactive"] == "postgres" && settings["initiator"] == "" {
		return 0, errors.New("use Deploy Now for Laravel Go with PostgreSQL")
	}
	var id int64
	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.Deployment]().WhereEq("request_id", token).First(ctx)
		if err == nil {
			if existing.ProjectID != p.ID {
				return ErrBusy
			}
			id = existing.OperationID
			return nil
		}
		if !db.IsNotFound(err) {
			return err
		}
		custom, e := model.Query[models.Operation]().WhereEq("server_id", p.ServerID).WhereEq("kind", "Custom SSH").WhereIn("status", []string{"running", "unknown"}).Exists(ctx)
		if e != nil || custom {
			return ErrBusy
		}
		busy, err := Busy(ctx, p.ID)
		if err != nil {
			return err
		}
		if busy {
			return ErrBusy
		}
		kind := "Deploy"
		if rollback != "" {
			kind = "Rollback"
		}
		target := p.Name
		if settings["initiator"] == "Codex" {
			target += " · Codex"
		}
		op := models.Operation{Kind: kind, Target: target, Status: "queued", ServerID: p.ServerID}
		if err := model.Create(ctx, &op); err != nil {
			return err
		}
		id = op.ID
		if p.Kind == "Static site" || p.Kind == "Laravel PHP" {
			s, err := model.Find[models.Server](ctx, p.ServerID)
			if err != nil {
				return err
			}
			if ownerRelease(p, s) && settings["migrationReview"] == "" && settings["switchSchema"] == "" && settings["rebuildSchema"] == "" {
				settings["execution"] = "owner"
			}
		}
		settings["rollback"] = rollback
		settings["current"] = p.Settings.V["current"]
		settings["version"] = "1"
		attempt := models.Deployment{ProjectID: p.ID, OperationID: op.ID, RequestID: token, Status: "queued", Settings: db.NewJSON(settings)}
		return model.Create(ctx, &attempt)
	})
	return id, err
}

func Deployments(ctx context.Context) error {
	jobs, err := model.Query[models.Deployment]().WhereIn("status", outstanding).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, job := range jobs {
		if job.Status == "unknown" && date.Now(ctx).Sub(job.UpdatedAt) < 30*time.Second {
			continue
		}
		if err := reconcile(ctx, job); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func reconcile(ctx context.Context, job models.Deployment) (failure error) {
	op, err := model.Find[models.Operation](ctx, job.OperationID)
	if err != nil {
		return err
	}
	p, err := model.Find[models.Project](ctx, job.ProjectID)
	if err != nil {
		return err
	}
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return err
	}
	if job.Status == "unknown" && p.Settings.V["interactive"] == "postgres" {
		return nil
	}
	actor := "Harbor"
	if job.Settings.V["initiator"] == "Codex" {
		actor = "Codex"
	}
	ctx = services.Begin(ctx, s.ID, op.ID, actor, op.Kind+" · "+p.Domain)
	defer func() {
		if failure != nil {
			services.Milestone(ctx, "unknown", "Unable to confirm this step. Check the live release before retrying.")
		}
	}()
	args := map[string]any{"token": job.RequestID, "offset": len(op.Steps.V)}
	if job.Status == "queued" {
		services.Stage(ctx, "Checking reviewed settings and release target")
		now := date.Now(ctx)
		job.Status = "running"
		op.Status = "running"
		op.StartedAt = &now
		if job.Settings.V["rollback"] == "" && p.Settings.V["current"] != "" {
			op.Summary = "Saving an encrypted backup and testing its restore on this Mac…"
			if job.Settings.V["migrationReview"] != "" {
				op.Summary = "Restoring the encrypted backup and rehearsing the approved migrations on this Mac…"
			}
		}
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := model.Save(ctx, &job); err != nil {
				return err
			}
			return model.Save(ctx, &op)
		}); err != nil {
			return err
		}
		args["runner"] = nginxHelper + "\n" + ownership + "\n" + ops.Retention + "\n" + runner
		if job.Settings.V["migrationReview"] != "" || job.Settings.V["switchSchema"] != "" || job.Settings.V["rebuildSchema"] != "" {
			database, err := ops.Assets.ReadFile("database.py")
			if err != nil {
				return err
			}
			args["runner"] = string(database) + "\n" + ops.Migrations + "\n" + rebuildRunner + "\n" + args["runner"].(string)
		}
		args["project"] = p
		args["settings"] = job.Settings.V
		args["rollback"] = job.Settings.V["rollback"]
	}
	var result outcome
	scope := job.Settings.V["approvedScope"]
	changed := args["runner"] != nil && scope != "" && scope != models.PlanDigest(s, p, "release")
	initial := p.Settings.V["interactive"] == "postgres" && p.Settings.V["current"] == "" && job.Settings.V["initial"] == "yes" && job.Settings.V["rollback"] == ""
	var backupErr error
	if !changed && !initial && args["runner"] != nil && (job.Settings.V["rollback"] == "" || job.Settings.V["switchSchema"] != "") && (p.Settings.V["current"] != "" || p.Settings.V["interactive"] == "postgres") {
		backupErr = services.From(ctx).BeforeDeployment(services.DeploymentBackup(ctx, op.ID, job.Settings.V["migrationReview"]), s, p)
	}
	if args["runner"] != nil && !changed && backupErr == nil {
		services.Stage(ctx, "Starting the release on the server")
	}
	if backupErr != nil {
		result = outcome{Status: "failed", Summary: "Deployment stopped before release. " + backupErr.Error()}
	} else if changed {
		result = outcome{Status: "failed", Summary: "Website settings changed after approval. Review the current mapping before deploying."}
	} else if p.Settings.V["interactive"] == "postgres" {
		if args["runner"] == nil {
			services.Milestone(ctx, "unknown", "Interrupted · verify live revision before retrying")
			job.Status = "unknown"
			op.Status = "unknown"
			op.Summary = "Interrupted Go release. Check the active revision and service health before retrying."
			return db.Transaction(ctx, func(ctx context.Context) error {
				if e := model.Save(ctx, &job); e != nil {
					return e
				}
				return model.Save(ctx, &op)
			})
		}
		result = runPostgres(ctx, s, p, job, initial)
	} else if job.Settings.V["execution"] == "owner" {
		if !ownerRelease(p, s) {
			return errors.New("owner release no longer matches the saved connection")
		}
		args["ownerMode"] = true
		var out []byte
		out, err = services.From(ctx).Remote(ctx, s, dispatch, args)
		if err == nil {
			if len(out) > 2<<20 {
				err = errors.New("response too large")
			} else {
				err = json.Unmarshal(out, &result)
			}
		}
	} else {
		err = privileged(ctx, s, dispatch, args, &result)
	}
	if err != nil {
		result = outcome{Status: "unknown", Summary: "No acknowledgement. Checking the remote unit without replaying the operation."}
	}
	saveErr := db.Transaction(ctx, func(ctx context.Context) error {
		if result.Status == "failed" && job.Settings.V["blueprint"] != "" && strings.Contains(result.Summary, "Inspect the isolated schema") {
			job.Settings.V["failedIsolation"] = "yes"
		}
		job.Status = result.Status
		op.Status = result.Status
		op.Summary = result.Summary
		if result.Steps != nil {
			op.Steps = db.NewJSON(append(op.Steps.V, result.Steps...))
			job.Revision = result.Revision
			job.Previous = result.Previous
			job.Candidate = result.Candidate
		}
		if result.Status == "success" || result.Status == "failed" {
			now := date.Now(ctx)
			op.FinishedAt = &now
			if result.Status == "success" {
				if job.Settings.V["rollback"] == "" && p.Settings.V["interactive"] != "postgres" {
					for _, key := range []string{"provision", "profile", "invoiceBackup", "schedulerScript", "workerScript", "scheduler", "sqlite", "php", "environment", "mailpit", "meilisearch", "node", "packageManager", "modernYarn", "goVersion", "trigger", "adoptedRevision", "workflow", "deployKey", "legacyRoot", "legacyRevision"} {
						job.Settings.V[key] = p.Settings.V[key]
					}
					delete(job.Settings.V, "approvedScope")
					delete(job.Settings.V, "migrationReview")
					p.Settings = db.NewJSON(maps.Clone(job.Settings.V))
				}
				p.Settings.V["current"] = result.Candidate
				if schema := job.Settings.V["switchSchema"]; schema != "" {
					p.Settings.V["runtimeSchema"] = schema
					p.Settings.V["runtimeAccount"] = runtimeFor(p.Root, schema)
					p.Settings.V["rebuildSchema"] = ""
					if strings.HasPrefix(schema, "hbnew") && result.Candidate != p.Settings.V["legacyAnchor"] {
						p.Settings.V["rebuildSchema"] = schema
					}
					for _, k := range []string{"sourceSchema", "sourceRevision", "switchRevision", "switchSchema", "blueprint"} {
						delete(p.Settings.V, k)
					}
					delete(job.Settings.V, "blueprint")
				}
				if job.Settings.V["switchSchema"] != "" || p.Settings.V["rebuildSchema"] != "" {
					if err := saveBinding(ctx, s, p); err != nil {
						return err
					}
				}
				if err := model.Save(ctx, &p); err != nil {
					return err
				}
			}
			if _, err := QueueScan(ctx, s); err != nil {
				return err
			}
		}
		if err := model.Save(ctx, &job); err != nil {
			return err
		}
		return model.Save(ctx, &op)
	})
	if saveErr == nil {
		for _, step := range result.Steps {
			if step.Name == "Set up monitoring" && step.Status == "warning" {
				services.Milestone(ctx, "warning", "Release active. Review monitoring configuration and incidents.")
				continue
			}
			if text := releaseStages[step.Name]; text != "" {
				services.Milestone(ctx, "done", text)
			}
		}
		switch result.Status {
		case "running":
			if text := releaseStages[strings.TrimPrefix(result.Summary, "Running · ")]; text != "" && strings.HasPrefix(result.Summary, "Running · ") {
				services.Stage(ctx, text)
			}
		case "success":
			services.Milestone(ctx, "success", "Active release verified")
		case "failed":
			services.Milestone(ctx, "failed", "Release stopped · review recovery in Activity")
		case "unknown":
			if p.Settings.V["interactive"] == "postgres" {
				services.Milestone(ctx, "unknown", "Interrupted · verify live revision before retrying")
			} else {
				services.Stage(ctx, "Checking the remote release without retrying")
			}
		}
	}
	if saveErr == nil && (result.Status == "success" || result.Status == "failed") {
		services.Notify(op.Kind + " · " + p.Domain + " · " + result.Status)
	}
	return saveErr
}

var releaseStages = map[string]string{"Set up monitoring": "Configure and verify local monitoring", "Preflight": "Preflight", "Verify nginx and worker ownership": "Verify nginx and worker ownership", "Validate rollback": "Validate rollback", "Clone repository": "Clone repository", "Link shared files": "Link shared files", "Build": "Build the application", "Migrate": "Migrate", "Candidate health": "Candidate health", "Verify migration inputs": "Verify migration inputs", "Apply reviewed columns and verify migration history": "Apply reviewed columns and verify migration history", "Verify previous release against updated database": "Verify previous release against updated database", "Check Laravel migration status": "Check Laravel migration status", "Activation": "Switch traffic to the new release", "Live health": "Check live website health", "Post-deployment": "Post-deployment", "Retention": "Keep the latest three releases"}
