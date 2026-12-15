package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/ops"
	"app/services"
)

//go:embed remote/provision.py
var provisionBody string

//go:embed remote/enroll.py
var enrollment string

var enrollmentScript = enrollment + "\nrenewal_hook = " + strconv.Quote(ops.RenewalHook) + "\n"
var provisionScript = enrollmentScript + provisionBody

type Preparation struct {
	Completed   []string `json:"completed,omitempty"`
	OK          bool     `json:"ok"`
	Message     string   `json:"message"`
	PublicKey   string   `json:"publicKey,omitempty"`
	ID          int64    `json:"id"`
	OperationID int64    `json:"operationId"`
}

func validPlan(p models.Plan) bool {
	if p.Revision != "" && !shaPattern.MatchString(p.Revision) || !validRuntime(p) || p.Name == "" || len(p.Name) > 100 || !regexp.MustCompile(`^[a-z][a-z0-9_]{1,25}$`).MatchString(p.Owner) {
		return false
	}
	if len(p.Domain) > 253 || !regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`).MatchString(p.Domain) || p.Repo == "" || Repository(p.Repo) != p.Repo || !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$`).MatchString(p.Branch) {
		return false
	}
	if path.Clean(p.Root) != p.Root || !strings.HasPrefix(p.Root, "/var/www/"+p.Owner+"/") || !regexp.MustCompile(`^/[a-zA-Z0-9_/-]+$`).MatchString(p.Root) {
		return false
	}
	if p.Workers < 0 || p.Workers > 16 || p.Instances < 1 || p.Instances > 8 || p.Database && p.Kind != "Laravel PHP" || p.Static && p.Kind != "Next.js" {
		return false
	}
	if p.SQLite && p.Kind != "Laravel Go" || p.Output != "" && (p.Kind != "Static site" || !regexp.MustCompile(`^[a-zA-Z0-9_-]+(/[a-zA-Z0-9_-]+)*$`).MatchString(p.Output)) {
		return false
	}
	switch p.Kind {
	case "Laravel PHP":
		return regexp.MustCompile(`^8\.[0-9]$`).MatchString(p.PHP)
	case "Laravel Go":
		return true
	case "Next.js", "Static site":
		return p.Workers == 0 && !p.Scheduler
	}
	return false
}

// Only mail capture can be added between key preparation and private staging.
func MatchesPreparedSite(saved, requested models.Plan) bool {
	if requested.Profile == ProductionProfile && requested.Mailpit && validPlan(requested) {
		saved.Mailpit = true
	}
	return saved == requested
}

func Provision(ctx context.Context, s models.Server, spec models.Plan, id int64, phase string) (Preparation, error) {
	return ProvisionPinned(ctx, s, spec, id, phase, "", GitHost{})
}
func ProvisionPinned(ctx context.Context, s models.Server, spec models.Plan, id int64, phase, revision string, pin GitHost) (Preparation, error) {
	fromAgent := revision != ""
	spec.Repo = Repository(spec.Repo)
	var attempt models.Provision
	var op models.Operation
	var err error
	if id != 0 {
		attempt, err = model.Query[models.Provision]().WhereEq("server_id", s.ID).Find(ctx, id)
		if err != nil {
			return Preparation{}, err
		}
		if attempt.Status == "complete" {
			return Preparation{Message: "Already provisioned."}, nil
		}
		if revision != "" && spec != attempt.Spec.V {
			if phase != "finish" || !MatchesPreparedSite(attempt.Spec.V, spec) {
				return Preparation{Message: "Plan changed"}, nil
			}
		} else {
			spec = attempt.Spec.V
		}
		op, err = model.Find[models.Operation](ctx, attempt.OperationID)
		if err != nil {
			return Preparation{}, err
		}
	} else {
		if !validPlan(spec) || s.ID != spec.ServerID || phase == "finish" {
			return Preparation{Message: "Verify the user, domain, Git SSH URL, project path and runtime options."}, nil
		}
		token := make([]byte, 16)
		if _, err := rand.Read(token); err != nil {
			return Preparation{}, err
		}
		attempt = models.Provision{ServerID: s.ID, Token: hex.EncodeToString(token), Root: spec.Root, Spec: db.NewJSON(spec), Status: "prepare"}
	}
	if spec.Revision != "" {
		if revision != "" && revision != spec.Revision {
			return Preparation{Message: "Review the changed revision."}, nil
		}
		revision = spec.Revision
	}
	if id != 0 && op.Status == "unknown" && phase != "check" && fromAgent {
		return Preparation{ID: id, OperationID: op.ID, Message: "Previous setup outcome unknown. Verify the remote state before resuming."}, nil
	}
	if phase != "check" && phase != "prepare" && phase != "finish" {
		return Preparation{Message: "Invalid provisioning phase."}, nil
	}
	if phase == "finish" && attempt.Status != "finish" || phase == "prepare" && attempt.Status != "prepare" {
		return Preparation{Message: "Refresh Projects and resume the current step."}, nil
	}
	if pin.entry != "" && (phase != "prepare" || TrustedGitHost(ctx, spec.Repo) != pin) {
		return Preparation{Message: "Git host trust changed. Request a new review."}, nil
	}
	if phase == "prepare" && id == 0 {
		now := date.Now(ctx)
		target := spec.Name
		if fromAgent {
			target += " · Codex"
		}
		op = models.Operation{ServerID: s.ID, Target: target, Kind: "Create project", StartedAt: &now, Status: "running"}
		err = db.Transaction(ctx, func(ctx context.Context) error {
			if err := model.Create(ctx, &op); err != nil {
				return err
			}
			attempt.OperationID = op.ID
			return model.Create(ctx, &attempt)
		})
		if db.IsUniqueViolation(err) {
			return Preparation{Message: "This path already has a plan. Resume it from Projects."}, nil
		}
		if err != nil {
			return Preparation{}, err
		}
	}
	if phase != "check" {
		services.LinkOperation(ctx, op.ID)
	}
	services.Stage(ctx, map[string]string{"check": "Verify website requirements", "prepare": "Prepare website directories and repository access", "finish": "Verify the revision and configure website services"}[phase])
	var res Preparation
	payload := map[string]any{"gitHost": pin.entry, "revision": revision, "phase": phase, "token": attempt.Token, "spec": spec}
	if spec.Profile != "" && phase == "finish" {
		if services.From(ctx).Administrator.Status(s) != "unlocked" {
			return res, services.ErrLocked
		}
		if spec.Mailpit || spec.PublicPreview {
			preview, e := previewSecret(ctx, attempt, "preview")
			if e != nil {
				return res, e
			}
			payload["preview"] = preview
		} else {
			password, e := services.Dialog(ctx, "Private preview · "+spec.Domain, "Save a password for the preview user. Enter 16–128 letters, digits or . _ ~ - from your password manager.", "secret")
			if e != nil {
				return res, e
			}
			defer clear(password)
			if !regexp.MustCompile(`^[a-zA-Z0-9._~-]{16,128}$`).Match(password) {
				return res, fmt.Errorf("Invalid preview password format")
			}
			payload["preview"] = string(password)
		}
		if spec.Mailpit {
			if spec.InvoiceBackup {
				key, e := previewSecret(ctx, attempt, "backup")
				if e != nil {
					return res, e
				}
				payload["backup"] = key
			}
		} else {
			values, e := privateValues(ctx, spec.Domain, configurationKeys(spec.InvoiceBackup))
			if e != nil {
				return res, e
			}
			payload["values"] = values
		}
	}
	err = privilegedWithin(ctx, s, mysqlHelper+"\n"+addonScript+"\n"+productionScript+"\n"+provisionScript, payload, &res, 10*time.Minute)
	if err != nil {
		res = Preparation{Message: "No verified response. Inspect Activity and remote state before resuming."}
	}
	if phase == "check" {
		return res, nil
	}
	res.ID = attempt.ID
	res.OperationID = op.ID
	op.Summary = res.Message
	op.Status = "failed"
	if err != nil {
		op.Status = "unknown"
	}
	if res.OK {
		op.Status = "waiting"
		if phase == "prepare" {
			attempt.PublicKey = res.PublicKey
			attempt.Status = "finish"
		}
	}
	for _, completed := range res.Completed {
		op.Steps.V = append(op.Steps.V, models.Step{Name: completed, Status: "success", At: date.Now(ctx)})
	}
	op.Steps.V = append(op.Steps.V, models.Step{Name: phase, Status: op.Status, At: date.Now(ctx), Detail: res.Message})
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if phase == "finish" && res.OK {
			attempt.Spec.V = spec
			p, settings := newProject(spec)
			settings["expectedRevision"] = revision
			p.Settings.V["provision"] = attempt.Token
			if err := model.Create(ctx, &p); err != nil {
				return err
			}
			deployment, err := QueueDeployment(ctx, p, attempt.Token, settings, "")
			if err != nil {
				return err
			}
			res.OperationID = deployment
			attempt.Status = "complete"
			op.Status = "success"
			now := date.Now(ctx)
			op.FinishedAt = &now
			op.Summary = fmt.Sprintf("First deployment queued · #%d", deployment)
		}
		if err := model.Save(ctx, &op); err != nil {
			return err
		}
		return model.Save(ctx, &attempt)
	})
	return res, err
}

func newProject(p models.Plan) (models.Project, models.Resource) {
	links := map[string]string{"nginx:" + p.Domain: "exclusive"}
	if p.Database {
		links["mysql:"+p.Owner] = "exclusive"
	}
	if p.TLS {
		links["certificates:"+p.Domain] = "exclusive"
	}
	for i := 0; i < p.Workers; i++ {
		links[fmt.Sprintf("systemd:harbor-%s-worker-%d.service", p.Owner, i)] = "exclusive"
	}
	settings := models.Resource{"health": "/", "scheme": "http", "instances": strconv.Itoa(p.Instances), "php": p.PHP}
	if p.Scheduler {
		settings["scheduler"] = "yes"
		command := "./app"
		if p.Kind == "Laravel PHP" {
			command = "php" + p.PHP + " artisan"
		}
		entry := "* * * * * cd " + p.Root + "/current && " + command + " schedule:run"
		if p.SchedulerScript {
			entry = "* * * * * cd " + p.Root + "/current && PATH=/opt/harbor/sites/" + p.Owner + "/bin:/usr/bin:/bin /bin/bash provision/crontab/scheduler.sh"
		}
		hash := sha256.Sum256([]byte(entry))
		links["projectCron:"+p.Owner+":"+hex.EncodeToString(hash[:8])] = "exclusive"
	}
	if p.Static {
		settings["static"] = "yes"
	}
	if p.TLS {
		settings["scheme"] = "https"
	}
	if p.Environment != "" {
		settings["environment"] = p.Environment
	}
	if p.GoVersion != "" {
		settings["goVersion"] = p.GoVersion
	}
	if p.Node != "" {
		settings["node"] = p.Node
	}
	if p.ModernYarn {
		settings["modernYarn"] = "yes"
	}
	if p.PackageManager != "" {
		settings["packageManager"] = p.PackageManager
	}
	for service, enabled := range map[string]bool{"mailpit": p.Mailpit, "meilisearch": p.Meilisearch} {
		if enabled {
			settings[service] = "yes"
			links["managed:harbor-"+p.Owner+"-"+service+".service"] = "exclusive"
		}
	}
	frontend := "if [ -f package.json ]; then\n" + frontendBuild(p) + "\nfi"
	switch p.Kind {
	case "Laravel PHP":
		php := "php" + p.PHP
		settings["build"] = php + " \"$(command -v composer)\" install --no-dev --no-interaction --prefer-dist --optimize-autoloader\n" + frontend + "\n" + php + " artisan optimize\n" + php + " artisan storage:link"
		settings["migrate"] = php + " artisan migrate --force"
		if p.Profile != "" {
			settings["profile"] = p.Profile
			if p.Health != "" {
				settings["health"] = p.Health
			}
			if p.InvoiceBackup {
				settings["invoiceBackup"] = "yes"
			}
			if p.SchedulerScript {
				settings["schedulerScript"] = "yes"
			}
			if p.WorkerScript {
				settings["workerScript"] = "yes"
			}
			settings["build"] = productionBuild(p)
			links["managed:harbor-"+p.Owner+"-redis.service"] = "exclusive"
		}
	case "Laravel Go":
		settings["health"] = "/up"
		settings["build"] = frontend + "\ngo build -o app ."
		settings["migrate"] = ""
		if p.SQLite {
			settings["sqlite"] = "yes"
			settings["migrate"] = "./app migrate --force"
		}
	case "Next.js":
		settings["build"] = frontendBuild(p)
	default:
		settings["build"] = frontend
	}
	initial := models.Resource{}
	for k, v := range settings {
		initial[k] = v
	}
	return models.Project{ServerID: p.ServerID, Name: p.Name, Root: p.Root, Owner: p.Owner, Kind: p.Kind, Domain: p.Domain, Repo: p.Repo, Branch: p.Branch, Links: db.NewJSON(links), Settings: db.NewJSON(initial)}, settings
}

func ValidSite(spec models.Plan) bool {
	if spec.Kind == "Laravel Go + PostgreSQL" {
		spec.Kind = "Laravel Go"
		_, err := PostgresProject(spec)
		return err == nil
	}
	return validPlan(spec)
}
