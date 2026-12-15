package actions

import (
	"app/models"
	"app/ops"
	"app/services"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"go.laravel.com/model"
)

func (c *ReleaseCheck) Rewritten() bool {
	for _, b := range c.Blockers {
		if b.Code == "history_changed" || b.Code == "history_removed" {
			return true
		}
	}
	return false
}

func (c *ReleaseCheck) Alternative() string {
	return "If this is an intentional rebuild, rehearse the candidate on an empty isolated MySQL 8 database. Review a separate database switch. Existing accounts and content stay on the old release. Never reset or import over the live database."
}

func PrepareRebuild(ctx context.Context, p models.Project, live, candidate string) (ReleasePlan, error) {
	plan, err := PrepareRelease(ctx, p, false)
	var problem *ReleaseCheck
	if !errors.As(err, &problem) || !problem.Rewritten() {
		if err != nil {
			return plan, err
		}
		return plan, ReviewChanged()
	}
	if !shaPattern.MatchString(live) || live != problem.Previous || candidate != problem.Revision || candidate != plan.Revision {
		return plan, ReviewChanged()
	}
	review, e := models.LatestReview(ctx, p, "database")
	if e != nil || review.ID == 0 || runtimeFor(p.Root, review.DatabaseName) != review.Runtime {
		return plan, DatabaseCheckRequired()
	}
	latest, e := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
	if e != nil || latest.Status == "unknown" || latest.Status == "running" || latest.Status == "queued" {
		return plan, ErrBusy
	}
	if latest.Status == "failed" && latest.Settings.V["blueprint"] != "" && latest.Settings.V["sourceRevision"] == live && latest.Settings.V["expectedRevision"] == candidate && latest.Settings.V["failedIsolation"] == "yes" {
		return plan, checkFailure("partial_rebuild")
	}
	return prepareBlueprint(ctx, p, plan, live)
}

func prepareBlueprint(ctx context.Context, p models.Project, plan ReleasePlan, live string) (ReleasePlan, error) {
	cfg := p.Settings.V
	if cfg["scheduler"] == "yes" || cfg["rebuildSchema"] != "" || cfg["legacyAnchor"] != "" || cfg["migrate"] != "" || cfg["scheme"] != "https" || p.Kind != "Laravel PHP" {
		return plan, checkFailure("rebuild_setup")
	}
	for key := range p.Links.V {
		if strings.HasPrefix(key, "systemd:") || strings.HasPrefix(key, "supervisor:") || strings.HasPrefix(key, "cron:") {
			return plan, checkFailure("rebuild_setup")
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return plan, checkFailure("rehearsal")
	}
	file := filepath.Join(dir, "Harbor Rehearsals", live+"-"+plan.Revision+".json")
	info, e := os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return plan, checkFailure("rehearsal")
	}
	raw, e := os.ReadFile(file)
	var recipe struct {
		Live, Candidate string
		Tables, Files   map[string]string
	}
	if e != nil || json.Unmarshal(raw, &recipe) != nil || recipe.Live != live || recipe.Candidate != plan.Revision || len(recipe.Files) == 0 || recipe.Tables["migrations"] == "" {
		return plan, checkFailure("rehearsal")
	}
	for name, digest := range recipe.Files {
		if !migrationFile.MatchString("database/migrations/"+name+".php") || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(digest) {
			return plan, checkFailure("rehearsal")
		}
	}
	for name, ddl := range recipe.Tables {
		if !regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$").MatchString(name) || !strings.HasPrefix(ddl, "CREATE TABLE `"+name+"` (") || strings.ContainsAny(ddl, ";\\/#") {
			return plan, checkFailure("rehearsal")
		}
	}
	// Check the same narrow CREATE TABLE grammar before approval and again on the server.
	validator := exec.CommandContext(ctx, "/usr/bin/python3", "-IB", "-c", `import re,json,sys
def require(ok, message):
    if not ok: raise ValueError(message)
stage=None
`+rebuildRunner+"\nrebuild_tables(json.load(sys.stdin))")
	validator.Stdin = strings.NewReader(string(raw))
	if validator.Run() != nil {
		return plan, checkFailure("rehearsal")
	}
	plan.Blueprint = string(raw)
	plan.Live = live
	plan.Scope = fmt.Sprintf("%x", sha256.Sum256([]byte(plan.Scope+"\n"+live+"\n"+plan.Revision+"\n"+plan.Blueprint)))
	plan.NewSchema = "hbnew" + plan.Scope[:16]
	return plan, nil
}

func (plan ReleasePlan) SwitchSummary() string {
	if plan.NewSchema != "" {
		return "\nSwitch traffic to a new empty MySQL database " + plan.NewSchema + " and private storage after backup and verification. Existing accounts and content will disappear from the website. No data will be imported. Rollback restores the old release and its database together.\nLive " + plan.Live + "\nRehearsal " + plan.Scope[:16]
	}
	if plan.SwitchSchema != "" {
		detail := "\nTarget revision " + plan.SwitchRevision
		if plan.StoragePin != "" {
			detail += "\nVerified retained storage pairing " + plan.StoragePin[:16]
		}
		return detail + "\nSwitch back to the retained database " + plan.SwitchSchema + " with its release. Newer writes stay on the other database."
	}
	return ""
}

func runtimeFor(root, schema string) string {
	return fmt.Sprintf("hb_%x", sha256.Sum256([]byte(root+"\n"+schema)))[:19]
}

func saveBinding(ctx context.Context, s models.Server, p models.Project) error {
	schema := p.Settings.V["runtimeSchema"]
	runtime := runtimeFor(p.Root, schema)
	if schema == "" || runtime != p.Settings.V["runtimeAccount"] {
		return ReviewChanged()
	}
	review := models.ProjectReview{ProjectID: p.ID, ServerID: s.ID, Area: "database", Scope: models.ReviewScope(s, p), State: "verified", DatabaseName: schema, Runtime: runtime, Migration: runtime + "_ddl"}
	return model.Create(ctx, &review)
}

// Earlier rebuilds verified both database logins but did not record the storage pair.
// Only accept that format when the two successful deployments agree on the source.
func LegacyRebuild(ctx context.Context, p models.Project, d models.Deployment) bool {
	cfg := d.Settings.V
	if cfg["sourceSchema"] == "" || cfg["sourceSchema"] != cfg["runtimeSchema"] || cfg["switchSchema"] == "" ||
		cfg["switchSchema"] != p.Settings.V["rebuildSchema"] || d.Previous == "" || d.Previous != p.Settings.V["legacyAnchor"] {
		return false
	}
	prior, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).WhereEq("status", "success").WhereEq("candidate", d.Previous).OrderByDesc("id").First(ctx)
	if err != nil || prior.ID >= d.ID || prior.Revision == "" || prior.Revision != cfg["sourceRevision"] {
		return false
	}
	op, err := model.Find[models.Operation](ctx, d.OperationID)
	if err != nil || op.Status != "success" || op.ServerID != p.ServerID {
		return false
	}
	verified := false
	for _, step := range op.Steps.V {
		switch step.Name {
		case "Verify retained storage and database pairing":
			return false
		case "Verify runtime database identity":
			verified = step.Status == "success"
		}
	}
	return verified
}

// Run only the storage check, without loading the activation script.
func verifyRollbackStorage(ctx context.Context, s models.Server, p models.Project, last models.Deployment, plan ReleasePlan) (string, error) {
	if services.From(ctx).Administrator.Status(s) != "unlocked" {
		return "", services.ErrLocked
	}
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		return "", err
	}
	input := map[string]any{
		"root": p.Root, "owner": p.Owner, "current": last.Candidate, "rollback": plan.Target,
		"schema": p.Settings.V["rebuildSchema"], "target": plan.SwitchSchema,
		"sourceRevision": plan.Live, "switchRevision": plan.SwitchRevision,
		"legacyAnchor": p.Settings.V["legacyAnchor"], "legacy": LegacyRebuild(ctx, p, last),
	}
	var pin string
	services.Stage(ctx, "Verify retained database and storage pairing")
	if err := privileged(ctx, s, string(db)+"\n"+rebuildRunner+"\n"+storagePreflight, input, &pin); err != nil {
		return "", fmt.Errorf("verify retained storage pairing: %w", err)
	}
	if len(pin) != 64 || !shaPattern.MatchString(pin) {
		return "", checkFailure("rollback")
	}
	return pin, nil
}

const storagePreflight = `
root, owner = Path(args["root"]), args["owner"]
prior, candidate = Path(args["current"]), Path(args["rollback"])
rebuilt, switch_schema = args["schema"], args["target"]
cfg = dict(args, runtimeSchema=rebuilt)
print(json.dumps(rollback_storage_pin(storage_receipt(rebuilt), args["legacy"])))
`
