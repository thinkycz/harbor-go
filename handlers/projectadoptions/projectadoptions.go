package projectadoptions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type adoption struct {
	PreviousRoot string `json:"previousRoot"`
	DeployKey    string `json:"deployKey"`
	Workflow     string `json:"workflow"`

	Trigger   string            `json:"trigger"`
	PHP       string            `json:"php"`
	UpdatedAt string            `json:"updatedAt"`
	ServerID  int64             `json:"serverId"`
	Root      string            `json:"root"`
	Current   string            `json:"current"`
	CheckedAt string            `json:"checkedAt"`
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	Domain    string            `json:"domain"`
	Repo      string            `json:"repo"`
	Branch    string            `json:"branch"`
	Links     map[string]string `json:"links"`
}

func (f *adoption) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.DeployKey, rule.Regex(`^(harbor-[A-Za-z0-9_-]{1,64})?$`)),
		rule.Field(&f.Workflow, rule.Regex(`^(standard|static-release|php-assets-first|php-assets-last|blocked-reset|blocked-layout)?$`)),
		rule.Field(&f.Trigger, rule.Regex(`^(active|paused|none|unknown)?$`)),
		rule.Field(&f.PHP, rule.Regex(`^(8\.[0-9])?$`)),
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Kind, rule.Required, rule.In("Laravel PHP", "Laravel Go", "Next.js", "Static site", "Unknown")),
		rule.Field(&f.Domain, rule.Max(253), rule.Regex(`^[a-zA-Z0-9.-]*$`)),
		rule.Field(&f.Repo, rule.Max(512), rule.Regex(`^((git@[a-zA-Z0-9.-]+:|https://[a-zA-Z0-9.-]+/|ssh://git@[a-zA-Z0-9.-]+/)[a-zA-Z0-9_./-]+)?$`)),
		rule.Field(&f.Branch, rule.Max(200), rule.Regex(`^([a-zA-Z0-9_][a-zA-Z0-9_./-]*)?$`)),
	)
}

func Store(r *web.Request) *web.Response {
	return persist(r, models.Project{})
}

func Update(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	return persist(r, p)
}

func persist(r *web.Request, p models.Project) *web.Response {
	f, err := r.Validate[adoption]()
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error { return saveMapping(ctx, f, &p) })
	if err != nil {
		return mappingFailure(err)
	}
	return web.Redirect(fmt.Sprintf("/projects/%d", p.ID))
}

type mappingError struct{ field, message string }

func (e mappingError) Error() string { return e.message }

func mappingFailure(err error) *web.Response {
	var invalid mappingError
	if errors.As(err, &invalid) {
		return web.Invalid(invalid.field, invalid.message)
	}
	return web.Fail(err)
}

func StoreBatch(r *web.Request) *web.Response {
	f, err := r.Validate[struct {
		Confirm  bool       `json:"confirm"`
		Projects []adoption `json:"projects"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if !f.Confirm || len(f.Projects) == 0 || len(f.Projects) > 100 {
		return web.Invalid("projects", "Confirm between one and 100 reviewed mappings.")
	}
	for i := range f.Projects {
		item := &f.Projects[i]
		if item.ServerID != f.Projects[0].ServerID {
			return web.Invalid("projects", "Review projects on one server at a time.")
		}
		item.Trigger = "active"
		failed, err := validation.Validate(r, item)
		if err != nil {
			return web.Fail(err)
		}
		if len(failed) > 0 {
			return web.InvalidErrors(failed)
		}
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		for i, item := range f.Projects {
			if err := saveMapping(ctx, item, &models.Project{}); err != nil {
				var invalid mappingError
				if errors.As(err, &invalid) {
					return mappingError{"projects", fmt.Sprintf("Mapping %d (%s) · %s", i+1, item.Name, invalid.message)}
				}
				return err
			}
		}
		return nil
	})
	if err != nil {
		return mappingFailure(err)
	}
	return web.Redirect(fmt.Sprintf("/servers/%d/projects", f.Projects[0].ServerID))
}

func checkMappingTarget(r context.Context, f adoption, p *models.Project) error {
	if p.ID != 0 {
		version, _ := time.Parse(time.RFC3339Nano, f.UpdatedAt)
		if f.ServerID != p.ServerID || (f.Root != p.Root && f.PreviousRoot != p.Root) || !version.Equal(p.UpdatedAt) || p.Settings.V["provision"] != "" {
			return mappingError{"root", "Reload the project and review its original server and root."}
		}
		busy, err := actions.Busy(r, p.ID)
		if err != nil {
			return err
		}
		if busy {
			return mappingError{"root", actions.ErrBusy.Error()}
		}
	}
	return nil
}

func saveMapping(r context.Context, f adoption, p *models.Project) error {
	if err := checkMappingTarget(r, f, p); err != nil {
		return err
	}
	rows, err := model.Query[models.Observation]().WhereEq("server_id", f.ServerID).Get(r)
	if err != nil {
		return err
	}
	var match models.Resource
	stamp, _ := time.Parse(time.RFC3339Nano, f.CheckedAt)
	available := map[string]models.Resource{}
	for _, row := range rows {
		if row.Issue != "" || row.CheckedAt == nil || !stamp.Equal(*row.CheckedAt) || date.Now(r).Sub(stamp) > 30*time.Minute {
			continue
		}
		for _, item := range row.Items.V {
			if row.Kind == "projects" && item["root"] == f.Root && item["current"] == f.Current {
				match = item
			}
			if row.Kind == "projects" {
				available["projects:"+item["root"]] = item
			}
			available[row.Kind+":"+item["name"]] = item
		}
	}
	if match == nil || !path.IsAbs(f.Root) || path.Clean(f.Root) != f.Root || f.Root == "/" {
		return mappingError{"root", "Scan again and review this site before adopting it."}
	}
	existing, err := model.Query[models.Project]().WhereEq("server_id", f.ServerID).Get(r)
	if err != nil {
		return err
	}
	for _, other := range existing {
		if other.Settings.V["legacyRoot"] == f.Root {
			return mappingError{"root", "This checkout is retained for recovery and shared files."}
		}
	}
	for key, scope := range f.Links {
		item := available[key]
		kind, _, _ := strings.Cut(key, ":")
		if kind == "systemd" || kind == "supervisor" {
			dir := path.Clean(item["directory"])
			if scope == "exclusive" && (item["owner"] == "root" || item["owner"] != match["owner"] || !strings.HasPrefix(dir+"/", f.Root+"/") || strings.HasPrefix(item["name"], "harbor-web-")) {
				return mappingError{"links", "An exclusive worker must run as this project owner inside this project."}
			}
		}
		for _, other := range existing {
			if other.ID != p.ID && other.Links.V[key] != "" && (scope == "exclusive" || other.Links.V[key] == "exclusive") {
				return mappingError{"links", "Another project already claims this resource. Review ownership."}
			}
		}
		if item == nil || (scope != "shared" && scope != "exclusive" && scope != "uncertain") {
			return mappingError{"links", "Review the resource associations."}
		}
	}
	if p.ID != 0 && match["owner"] != p.Owner {
		return mappingError{"root", "Owner changed. Review access before re-adopting this site."}
	}
	if f.Repo != "" && actions.Repository(f.Repo) == "" {
		return mappingError{"repo", "Choose a valid Git origin."}
	}
	if f.DeployKey != "" {
		f.Repo = actions.Repository(f.Repo)
	}
	if provider, _ := actions.RepositoryProvider(f.Repo); f.DeployKey != "" && provider == "Git" {
		return mappingError{"deployKey", "Select a GitHub or GitLab SSH repository for a project key."}
	}
	workflow := f.Workflow
	if workflow == "" {
		workflow = p.Settings.V["workflow"]
	}
	if (strings.HasPrefix(workflow, "php-") && f.Kind != "Laravel PHP") || (workflow == "static-release" && f.Kind != "Static site") {
		return mappingError{"workflow", "Review the workflow for this runtime."}
	}
	if p.ID != 0 && p.Root != f.Root {
		if !parallelRelease(*p, f, match, available) {
			return mappingError{"root", "Verify both checkouts, shared files, paused trigger and live nginx binding before moving the mapping."}
		}
		p.Settings.V["legacyRoot"] = p.Root
		p.Settings.V["legacyRevision"] = match["revision"]
		p.Settings.V["migrate"] = ""
	}
	if p.ID == 0 || p.Kind != f.Kind {
		p.Settings = db.NewJSON(models.Resource{})
	}
	p.ServerID, p.Root, p.Owner = f.ServerID, f.Root, match["owner"]
	p.Kind, p.Name, p.Domain = f.Kind, f.Name, f.Domain
	p.Repo, p.Branch, p.Links = f.Repo, f.Branch, db.NewJSON(f.Links)
	p.Settings.V["deployKey"] = f.DeployKey
	p.Settings.V["workflow"] = workflow
	p.Settings.V["current"] = f.Current
	p.Settings.V["adoptedRevision"] = match["revision"]
	if f.Trigger == "" {
		f.Trigger = "unknown"
	}
	p.Settings.V["trigger"] = f.Trigger
	if f.Kind == "Laravel PHP" {
		p.Settings.V["php"] = f.PHP
	}
	if p.ID == 0 {
		err = model.Create(r, p)
	} else {
		err = model.Save(r, p)
	}
	if err != nil {
		if db.IsUniqueViolation(err) {
			return mappingError{"root", "Already adopted on this server."}
		}
		return err
	}
	return nil
}

func parallelRelease(p models.Project, f adoption, live models.Resource, inventory map[string]models.Resource) bool {
	old := inventory["projects:"+p.Root]
	site := inventory["nginx:"+p.Domain]
	revision := p.Settings.V["adoptedRevision"]
	return p.Kind == "Laravel PHP" && p.Settings.V["workflow"] == "blocked-layout" && p.Settings.V["current"] == p.Root &&
		p.Settings.V["trigger"] == "paused" && f.Trigger == "paused" && f.Workflow == "php-assets-first" &&
		f.Domain == p.Domain && f.Repo == p.Repo && f.Branch == p.Branch && f.DeployKey == p.Settings.V["deployKey"] &&
		maps.Equal(f.Links, p.Links.V) && f.Links["nginx:"+p.Domain] == "exclusive" &&
		old["current"] == p.Root && old["sites"] == "" && old["owner"] == p.Owner && old["revision"] == revision &&
		revision != "" && live["revision"] == revision && live["type"] == p.Kind && f.Kind == p.Kind &&
		live["releases"] == "Yes" && path.Dir(f.Current) == f.Root+"/releases" && path.Clean(f.Current) == f.Current &&
		live["sites"] == p.Domain && live["branch"] == p.Branch && actions.SameRepository(live["repo"], p.Repo) &&
		live["environment"] == p.Root+"/.env" && live["storage"] == p.Root+"/storage" &&
		site["state"] == "Enabled" && site["root"] == f.Root+"/current/public" && site["php"] == f.PHP && f.PHP == p.Settings.V["php"]
}

// ReviewedMappings uses the same validation, inventory checks and transaction as desktop adoption.
func ReviewedMappings(ctx context.Context, server int64, p models.Project, raw string, apply bool) error {
	var items []adoption
	if json.Unmarshal([]byte(raw), &items) != nil || len(items) == 0 || len(items) > 100 || p.ID != 0 && len(items) != 1 {
		return errors.New("invalid mappings")
	}
	for i := range items {
		if items[i].ServerID != server {
			return errors.New("mismatched server")
		}
		if p.ID == 0 {
			items[i].Trigger = "active"
		}
		failed, err := validation.Validate(ctx, &items[i])
		if err != nil || len(failed) > 0 {
			return errors.New("invalid mapping")
		}
	}
	if !apply {
		return checkMappingTarget(ctx, items[0], &p)
	}
	return db.Transaction(ctx, func(tx context.Context) error {
		for _, item := range items {
			target := p
			if err := saveMapping(tx, item, &target); err != nil {
				return err
			}
		}
		return nil
	})
}
