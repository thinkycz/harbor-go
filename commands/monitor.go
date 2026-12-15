package commands

import (
	"app/handlers/readiness"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services"
	"go.laravel.com/console"
	"go.laravel.com/model"
)

type Monitor struct {
	server          int64
	draft           int64
	config, confirm string
}

func (*Monitor) Name() string { return "server:monitor" }
func (*Monitor) Description() string {
	return "Validate a local monitor config. Add --confirm with the exact server name to install it."
}
func (a *Monitor) Flags(f *flag.FlagSet) {
	f.Int64Var(&a.server, "server", 0, "Saved server ID")
	f.Int64Var(&a.draft, "draft", 0, "Saved configuration ID")
	f.StringVar(&a.config, "config", "", "Private monitor JSON path")
	f.StringVar(&a.confirm, "confirm", "", "Exact server name to install")
}
func (a *Monitor) Run(ctx context.Context, c *console.Console) error {
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	if a.confirm != "" && a.confirm != s.Name {
		return errors.New("server name mismatch")
	}
	var data []byte
	if a.draft > 0 && a.config == "" {
		draft, e := model.Query[models.MonitorDraft]().WhereEq("server_id", s.ID).Find(ctx, a.draft)
		if e != nil {
			return e
		}
		data = []byte(draft.Configuration)
	} else if a.draft == 0 && a.config != "" {
		data, err = os.ReadFile(a.config)
	} else {
		return errors.New("select one config file or saved draft")
	}
	if err != nil {
		return err
	}
	c.Line("Server-local monitoring · " + s.Name + " · " + s.RemoteUser + "@" + s.Host)
	apply := a.confirm != ""
	var config services.MonitorConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}
	if config.ObservationEnabled && apply {
		report, err := readiness.Build(ctx, s)
		if err != nil {
			return err
		}
		if err := readiness.BeforeObservation(report); err != nil {
			return err
		}
	}
	err = services.InstallMonitor(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, data, apply)
	if !apply {
		if err == nil {
			c.Line("Configuration valid. No changes made.")
		}
		return err
	}
	return recordJob(ctx, s, "Install local monitoring", nil, err)
}

type Control struct {
	server          int64
	action, confirm string
}

func (*Control) Name() string        { return "server:control" }
func (*Control) Description() string { return "Run a fixed helper action with interactive sudo" }
func (a *Control) Flags(f *flag.FlagSet) {
	f.Int64Var(&a.server, "server", 0, "Saved server ID")
	f.StringVar(&a.action, "action", "", "nginx-test, nginx-reload, monitor, renewal-check")
	f.StringVar(&a.confirm, "confirm", "", "Exact server name")
}
func (a *Control) Run(ctx context.Context, c *console.Console) error {
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	if a.confirm == "" || a.confirm != s.Name {
		return errors.New("confirm the exact server name")
	}
	c.Line("Server control · " + s.Name + " · " + s.RemoteUser + "@" + s.Host)
	err = services.Control(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, a.action)
	return recordJob(ctx, s, "Server control", nil, err)
}

type AdminTask struct {
	prompt                  services.Prompt
	ticket                  string
	server, project         int64
	task, confirm, projects string
}

func (*AdminTask) Name() string { return "server:admin" }
func (*AdminTask) Description() string {
	return "Preview and run a scoped operation with interactive sudo"
}
func (a *AdminTask) Flags(f *flag.FlagSet) {
	f.StringVar(&a.ticket, "plan", "", "Single-use reviewed plan")
	f.Int64Var(&a.server, "server", 0, "Server ID")
	f.StringVar(&a.projects, "projects", "", "Ordered projectID:schema pairs for db-isolate")
	f.Int64Var(&a.project, "project", 0, "Project ID")
	f.StringVar(&a.task, "task", "", "Operation")
	f.StringVar(&a.confirm, "confirm", "", "Exact server name")
}
func (a *AdminTask) Run(ctx context.Context, c *console.Console) error {
	var reviewed models.OperationPlan
	if a.ticket != "" {
		if a.projects != "" || a.server != 0 || a.project != 0 || a.task != "" || a.confirm != "" {
			return errors.New("pass only --plan")
		}
		plan, err := models.ConsumeAdminPlan(ctx, a.ticket)
		if err != nil {
			return err
		}
		reviewed = plan
		a.task, a.server, a.project = plan.Task, plan.ServerID, plan.ProjectID
	}
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	if a.prompt != nil && services.From(ctx).Administrator.Trust(s) == "trusted" {
		prompt := a.prompt
		a.prompt = func(text string, ask, hidden bool) ([]byte, error) {
			if ask && !hidden && strings.HasPrefix(text, "Type APPLY") {
				if services.From(ctx).Administrator.Trust(s) != "trusted" {
					return nil, services.ErrLocked
				}
				services.Stage(ctx, "Authorized by server trust")
				return []byte("APPLY"), nil
			}
			return prompt(text, ask, hidden)
		}
	}
	if a.ticket == "" && (a.confirm == "" || a.confirm != s.Name) {
		return errors.New("confirm the exact server name")
	}
	if a.projects != "" {
		if a.task != "db-isolate" || a.project != 0 {
			return errors.New("use --projects only with db-isolate and without --project")
		}
		return a.group(ctx, s)
	}
	var p models.Project
	switch a.task {
	case "db-isolate", "db-stage", "db-activate", "db-verify", "db-migrate", "db-recover":
		p, err = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, a.project)
		if err != nil {
			return err
		}
		if a.task == "db-verify" {
			check, e := PrepareDatabaseCheck(ctx, s, p)
			if e != nil {
				return e
			}
			if a.prompt == nil {
				return runDatabaseCheck(ctx, s, check)
			}
			if _, e = services.ServerDialog(ctx, s, "Verify database permissions", check.Summary, "approve"); e != nil {
				return e
			}
			if !reviewed.Valid(ctx, models.PlanDigest(s, p, a.task)) {
				return ErrDatabaseChanged
			}
			return VerifyDatabase(ctx, s.ID, p.ID, check.Digest)
		}
		if a.prompt != nil {
			ctx = services.WithDatabaseSession(ctx, s, a.prompt)
		}
		return a.database(ctx, s, p)
	case "process", "renew-due", "worker", "schedule", "php", "renewal":
		p, err = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, a.project)
		if err != nil {
			return err
		}
	case "forge-review", "forge-retire", "monitor", "disk", "clean-cache", "ubuntu-security", "ubuntu-patches", "audit", "mysql-create", "packages", "firewall", "restart", "database":
	default:
		return errors.New("unsupported task")
	}
	if a.ticket != "" && !reviewed.Valid(ctx, models.PlanDigest(s, p, a.task)) {
		return errors.New("target changed")
	}
	c.Line("Interactive review · " + s.Name + " · " + a.task + " · " + p.Domain)
	if a.task == "audit" {
		if a.prompt == nil {
			return (&AdminAudit{server: s.ID}).Run(ctx, c)
		}
		rows, err := services.From(ctx).Administrator.Audit(ctx, s)
		return recordJob(ctx, s, "Administrator audit", rows, err)
	}
	if a.prompt != nil {
		err = services.From(ctx).Administrator.Task(ctx, s, a.task, p, a.prompt)
	} else {
		err = services.AdminTask(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, a.task, p)
	}
	return recordJob(ctx, s, "Admin "+a.task+" "+p.Domain, nil, err)
}

func (a *AdminTask) database(ctx context.Context, s models.Server, p models.Project) error {
	d, err := databaseDeployment(ctx, p)
	if err != nil {
		return err
	}
	review, err := services.IsolateDatabase(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, a.task, p, d)
	return a.saveDatabase(ctx, s, p, review, err)
}

func databaseDeployment(ctx context.Context, p models.Project) (models.Deployment, error) {
	d, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
	if err != nil {
		return d, err
	}
	if d.Status == "failed" {
		d, err = model.Query[models.Deployment]().WhereEq("project_id", p.ID).WhereEq("status", "success").OrderByDesc("id").First(ctx)
		if err != nil {
			return d, err
		}
	}
	return d, nil
}

func (a *AdminTask) group(ctx context.Context, s models.Server) error {
	var targets []services.DatabaseTarget
	for _, pair := range strings.Split(a.projects, ",") {
		raw, schema, ok := strings.Cut(pair, ":")
		id, err := strconv.ParseInt(raw, 10, 64)
		if !ok || err != nil || id <= 0 || schema == "" {
			return errors.New("expected projectID:schema pairs")
		}
		p, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, id)
		if err != nil {
			return err
		}
		prior, err := models.LatestReview(ctx, p, "database")
		if err != nil {
			return err
		}
		if prior.ID != 0 {
			return errors.New("review the existing database receipt first")
		}
		d, err := databaseDeployment(ctx, p)
		if err != nil {
			return err
		}
		targets = append(targets, services.DatabaseTarget{Project: p, Deployment: d, Schema: schema})
	}
	reviews, runErr := services.RunDatabaseTasks(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, a.task, targets)
	var saveErr error
	for i, review := range reviews {
		saveErr = errors.Join(saveErr, a.saveDatabase(ctx, s, targets[i].Project, review, nil))
	}
	if runErr != nil {
		runErr = recordJob(ctx, s, "Database group stopped after "+strconv.Itoa(len(reviews)), nil, runErr)
	}
	return errors.Join(saveErr, runErr)
}

func (a *AdminTask) saveDatabase(ctx context.Context, s models.Server, p models.Project, review models.ProjectReview, err error) error {
	if err != nil {
		prior, e := models.LatestReview(ctx, p, "database")
		if e != nil {
			return errors.Join(err, e)
		}
		if prior.ID == 0 {
			return recordJob(ctx, s, "Database "+a.task+" "+p.Domain, nil, err)
		}
		review = prior
		review.ID = 0
		review.CreatedAt = time.Time{}
		review.UpdatedAt = time.Time{}
		review.State = "review"
		if errors.Is(err, services.ErrDatabaseLayout) {
			review.State = "layout_review"
		}
	}
	review.ProjectID, review.ServerID, review.Area, review.Scope = p.ID, s.ID, "database", models.ReviewScope(s, p)
	if e := model.Create(ctx, &review); e != nil {
		return errors.Join(err, e)
	}
	return recordJob(ctx, s, "Database "+a.task+" "+p.Domain, []models.Resource{{"name": review.DatabaseName, "detail": review.State + " · " + review.Runtime + " · " + review.Migration}}, err)
}

func DesktopTask(ctx context.Context, s models.Server, ticket string, draftID int64, revision string) (result string, failure error) {
	admin := services.From(ctx).Administrator
	if admin.Status(s) == "busy" {
		services.Milestone(ctx, "waiting", "Waiting for the current administrator check to finish")
		deadline := time.NewTimer(30 * time.Second)
		defer deadline.Stop()
		for admin.Status(s) == "busy" {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-deadline.C:
				return "", errors.New("administrator session still in use")
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	if admin.Status(s) != "unlocked" {
		return "", services.ErrLocked
	}
	if draftID != 0 {
		draft, err := model.Query[models.MonitorDraft]().WhereEq("server_id", s.ID).Find(ctx, draftID)
		if err != nil {
			return "", err
		}
		return ApplyReviewedMonitor(ctx, s, draft, revision)
	}
	plan, err := model.Query[models.OperationPlan]().WhereEq("server_id", s.ID).WhereEq("ticket", ticket).First(ctx)
	if err != nil || plan.Task == "deploy" {
		return "", errors.New("invalid request")
	}
	ctx = services.Begin(ctx, s.ID, 0, "Harbor", strings.ReplaceAll(plan.Task, "-", " ")+" · "+s.Name)
	defer func() { services.Finish(ctx, failure) }()
	services.Stage(ctx, "Checking server permissions and saved settings")
	var output strings.Builder
	ask := func(text string, question, hidden bool) ([]byte, error) {
		if !question {
			if output.Len()+len(text) > 32768 {
				return nil, errors.New("review too large")
			}
			output.WriteString(text)
			return nil, nil
		}
		kind := "input"
		if hidden {
			kind = "secret"
		} else if strings.HasPrefix(text, "Type APPLY") {
			kind = "approve"
			text = "Apply this change?"
		}
		body := output.String() + "\n" + text
		if len(body) > 4096 {
			return nil, errors.New("review too large")
		}
		output.Reset()
		return services.ServerDialog(ctx, s, s.Name+" · "+plan.Task, body, kind)
	}
	task := AdminTask{ticket: ticket, prompt: ask}
	err = task.Run(ctx, console.New(strings.NewReader(""), io.Discard, io.Discard))
	if plan.Task == "db-verify" {
		if err == nil {
			return "Database grants, migration lock and release access verified.", nil
		}
		var stage services.DatabaseStage
		if errors.As(err, &stage) && stage.Valid() {
			return stage.Error(), stage
		}
		if errors.Is(err, services.ErrDatabaseLayout) || errors.Is(err, ErrDatabaseChanged) {
			return err.Error(), err
		}
		return "Verification incomplete. Check the saved database, release paths and administrator access in Harbor.", err
	}
	if err != nil {
		return "", err
	}
	return output.String(), nil
}

// RecheckDatabase never changes credentials or runs migrations. Only a previously
// verified schema for this exact website can be rechecked during a human deploy.
func RecheckDatabase(ctx context.Context, p models.Project) error {
	s, err := model.Find[models.Server](ctx, p.ServerID)
	if err != nil {
		return err
	}
	last, err := models.LatestReview(ctx, p, "database")
	if err != nil {
		return err
	}
	if !(last.ID == 0 && services.ProvisionedMySQL(p)) && (last.ID == 0 || last.State != "verified" || last.Scope == models.ReviewScope(s, p)) {
		return nil
	}
	check, err := PrepareDatabaseCheck(ctx, s, p)
	if err != nil {
		return err
	}
	return VerifyDatabase(ctx, s.ID, p.ID, check.Digest)
}

func ApplyReviewedMonitor(ctx context.Context, s models.Server, draft models.MonitorDraft, revision string) (result string, failure error) {
	if draft.ServerID != s.ID {
		return "", errors.New("monitoring server mismatch")
	}
	admin := services.From(ctx).Administrator
	ctx = services.Begin(ctx, s.ID, 0, "Harbor", "Update monitoring · "+s.Name)
	defer func() { services.Finish(ctx, failure) }()
	var cfg services.MonitorConfig
	if err := json.Unmarshal([]byte(draft.Configuration), &cfg); err != nil {
		return "", err
	}
	if cfg.ObservationEnabled {
		report, e := readiness.Build(ctx, s)
		if e != nil {
			return "", e
		}
		if e = readiness.BeforeObservation(report); e != nil {
			return "", e
		}
	}
	live, err := admin.LiveMonitor(ctx, s)
	if err != nil {
		return "", err
	}
	if revision == "" || live.Revision != revision {
		return "", errors.New("Monitoring changed. Load live settings and compare again.")
	}
	diff, err := live.Compare(draft.Configuration)
	if err != nil {
		return "", err
	}
	if len(diff.Removed) > 0 {
		if _, err = services.ServerDialog(ctx, s, "Remove monitoring checks on "+s.Name+"?", "These checks will stop running.\n"+strings.Join(diff.Removed, "\n"), "approve"); err != nil {
			return "", err
		}
	}
	version := "Proposed by agent"
	if draft.ID != 0 {
		version = "Version " + strconv.FormatInt(draft.ID, 10)
	}
	if _, err = services.ServerDialog(ctx, s, "Apply monitoring to "+s.Name, diff.Summary()+"\n"+version+"\n"+draft.Configuration, "approve"); err != nil {
		return "", err
	}

	if draft.ID == 0 {
		if err = model.Create(ctx, &draft); err != nil {
			return "", err
		}
	}
	return "", recordJob(ctx, s, "Apply monitoring", nil, admin.ApplyMonitor(ctx, s, []byte(draft.Configuration), revision))
}
