package services

import (
	"app/models"
	"app/ops"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

var ErrDatabaseLayout = errors.New("Database grants and migration lock verified. The current and previous releases lack a common environment file. Check their database and storage paths before rollback or clearing cached settings.")

func MatchesDatabase(s models.Server, p models.Project, last models.ProjectReview) bool {
	if last.ID == 0 || last.ServerID != s.ID || p.ServerID != s.ID || last.ProjectID != p.ID || last.Area != "database" || p.Kind != "Laravel PHP" || !regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,63}$").MatchString(last.DatabaseName) {
		return false
	}
	if schema := p.Settings.V["runtimeSchema"]; schema != "" && schema != last.DatabaseName {
		return false
	}
	if account := p.Settings.V["runtimeAccount"]; account != "" && account != last.Runtime {
		return false
	}
	key := databaseIdentity(p, last.DatabaseName)
	return last.Runtime == key && last.Migration == key+"_ddl"
}
func databaseIdentity(p models.Project, schema string) string {
	return fmt.Sprintf("hb_%x", sha256.Sum256([]byte(p.Root+"\n"+schema)))[:19]
}

func databaseResult(p models.Project, task, raw string) (models.ProjectReview, error) {
	var review models.ProjectReview
	parts := strings.Fields(raw)
	states := map[string]string{"db-isolate": "verified", "db-stage": "staged", "db-activate": "verified", "db-verify": "verified", "db-recover": "recovered", "db-migrate": "active"}
	if len(parts) != 5 || parts[0] != "HARBOR_DB_1" || !regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,63}$").MatchString(parts[1]) ||
		parts[3] != states[task] || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(parts[4]) {
		return review, errors.New("invalid database receipt")
	}
	key := databaseIdentity(p, parts[1])
	if parts[2] != key {
		return review, errors.New("database identity does not match project")
	}
	review.DatabaseName, review.Runtime, review.Migration, review.State, review.Generation = parts[1], key, key+"_ddl", parts[3], parts[4]
	return review, nil
}

func databaseSpec(c Connection, p models.Project, d models.Deployment, verify bool) (map[string]any, error) {
	if p.Kind != "Laravel PHP" || p.Owner != c.Username || p.Owner == "root" || (p.Settings.V["trigger"] != "paused" && !(verify && p.Settings.V["trigger"] == "none")) ||
		!regexp.MustCompile("^8[.][0-9]$").MatchString(p.Settings.V["php"]) ||
		d.Status != "success" || d.ProjectID != p.ID || d.Candidate != p.Settings.V["current"] || d.Candidate == d.Previous ||
		path.Dir(d.Candidate) != p.Root+"/releases" || path.Dir(d.Previous) != p.Root+"/releases" {
		return nil, errors.New("require a paused PHP application with current and previous Harbor targets")
	}
	workers := []string{}
	for name, scope := range p.Links.V {
		if strings.HasPrefix(name, "supervisor:") {
			if scope != "exclusive" {
				return nil, errors.New("review shared workers first")
			}
			workers = append(workers, strings.TrimPrefix(name, "supervisor:"))
		}
	}
	health := p.Settings.V["health"]
	if health == "" {
		health = "/"
	}
	spec := map[string]any{"owner": p.Owner, "domain": p.Domain, "root": p.Root, "current": d.Candidate, "previous": d.Previous, "revision": d.Revision, "health": health, "php": p.Settings.V["php"], "workers": workers}
	if legacy := p.Settings.V["legacyRoot"]; legacy != "" {
		revision := p.Settings.V["legacyRevision"]
		if !path.IsAbs(legacy) || path.Clean(legacy) != legacy || legacy == p.Root || path.Dir(legacy) != path.Dir(p.Root) || !regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$").MatchString(revision) {
			return nil, errors.New("review the retained checkout and revision before isolation")
		}
		spec["legacyRoot"], spec["legacyRevision"] = legacy, revision
	}
	return spec, nil
}

type DatabaseTarget struct {
	Project    models.Project
	Deployment models.Deployment
	Schema     string
}

func IsolateDatabase(ctx context.Context, c Connection, task string, p models.Project, d models.Deployment) (models.ProjectReview, error) {
	reviews, err := RunDatabaseTasks(ctx, c, task, []DatabaseTarget{{Project: p, Deployment: d}})
	if err != nil {
		return models.ProjectReview{}, err
	}
	return reviews[0], nil
}

type dbSessionKey struct{}
type dbSession struct {
	s   models.Server
	ask Prompt
}

func WithDatabaseSession(ctx context.Context, s models.Server, ask Prompt) context.Context {
	return context.WithValue(ctx, dbSessionKey{}, dbSession{s, ask})
}
func RunDatabaseTasks(ctx context.Context, c Connection, task string, targets []DatabaseTarget) ([]models.ProjectReview, error) {
	if len(targets) == 0 || len(targets) > 10 {
		return nil, errors.New("select one to ten projects")
	}
	specs := []any{}
	roots, schemas := map[string]bool{}, map[string]bool{}
	for _, target := range targets {
		spec, err := databaseSpec(c, target.Project, target.Deployment, task == "db-verify")
		if err != nil {
			return nil, err
		}
		var schema any
		if len(targets) > 1 || target.Schema != "" {
			if (task != "db-isolate" && !(task == "db-verify" && len(targets) == 1)) || !regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,63}$").MatchString(target.Schema) || roots[target.Project.Root] || schemas[target.Schema] {
				return nil, errors.New("require distinct projects and schemas for group isolation")
			}
			roots[target.Project.Root], schemas[target.Schema] = true, true
			schema = target.Schema
		}
		if task == "db-verify" {
			if target.Schema == "" || len(targets) != 1 {
				return nil, errors.New("verification requires a saved database")
			}
			if rebuilt := target.Project.Settings.V["rebuildSchema"]; rebuilt != "" {
				if rebuilt != target.Schema || target.Project.Settings.V["runtimeSchema"] != rebuilt || !regexp.MustCompile("^hbnew[0-9a-f]{16}$").MatchString(rebuilt) {
					return nil, errors.New("review the rebuilt database binding")
				}
				prev := rebuilt
				if from := target.Deployment.Settings.V["sourceSchema"]; from != "" {
					if target.Deployment.Settings.V["switchSchema"] != rebuilt {
						return nil, errors.New("review the previous schema binding")
					}
					prev = from
					spec["previousRevision"] = target.Deployment.Settings.V["sourceRevision"]
				}
				spec["previousSchema"] = prev
			}
		}
		specs = append(specs, []any{spec, schema})
	}
	code, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		return nil, err
	}
	owner, err := ops.Assets.ReadFile("database_owner.py")
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal([]any{task, specs, string(owner)})
	if err != nil {
		return nil, err
	}
	program := string(code) + "\ntask, targets, owner = json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(data) + "'))\nfor spec, schema in targets:\n    database(task, spec, owner, schema)\n"
	command := `cd / && exec sudo -k -- /usr/bin/python3 -IB -c 'import base64;exec(base64.b64decode("` + base64.StdEncoding.EncodeToString([]byte(program)) + `"))'`
	output := &auditOutput{}
	if d, ok := ctx.Value(dbSessionKey{}).(dbSession); ok {
		layoutIssue := false
		_, err = From(ctx).Administrator.Run(ctx, d.s, []byte(program), func(text string, question, secret bool) ([]byte, error) {
			if !question && task == "db-verify" && strings.TrimSpace(text) == "HARBOR_DB_ENVIRONMENT_MISMATCH" {
				layoutIssue = true
				return nil, nil
			}
			if !question && strings.HasPrefix(text, "\x1eHARBOR_DB_1 ") {
				output.data.WriteString(text[1:])
				return nil, nil
			}
			return d.ask(text, question, secret)
		})
		if layoutIssue && err != nil {
			return nil, ErrDatabaseLayout
		}
	} else {
		err = interactive(ctx, c, 20*time.Minute, command, output)
	}
	return databaseReceipts(targets, task, output.data.String(), err)
}

func databaseReceipts(targets []DatabaseTarget, task, raw string, runErr error) ([]models.ProjectReview, error) {
	fields := strings.Fields(raw)
	reviews := []models.ProjectReview{}
	for _, target := range targets {
		if len(fields) < 5 {
			break
		}
		review, err := databaseResult(target.Project, task, strings.Join(fields[:5], " "))
		if err != nil || target.Schema != "" && review.DatabaseName != target.Schema {
			return reviews, errors.Join(runErr, errors.New("unexpected database receipt"))
		}
		reviews = append(reviews, review)
		fields = fields[5:]
	}
	if len(fields) > 0 || len(reviews) != len(targets) {
		return reviews, errors.Join(runErr, errors.New("incomplete database session. Check the last project before retrying"))
	}
	return reviews, runErr
}
