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
	"strings"
)

func PostgresProject(spec models.Plan) (models.Project, error) {
	if !validPlan(spec) || spec.Kind != "Laravel Go" || spec.Root != "/var/www/"+spec.Owner+"/"+spec.Owner || spec.Owner == "postgres" {
		return models.Project{}, errors.New("invalid project, owner, domain or SSH origin")
	}
	p, _ := newProject(spec)
	delete(p.Links.V, "mysql:"+p.Owner)
	for key := range p.Links.V {
		if strings.HasPrefix(key, "projectCron:") {
			delete(p.Links.V, key)
		}
	}
	p.Links.V["postgres:"+p.Owner] = "exclusive"
	for _, unit := range []string{"web.service", "schedule.timer", "backup.timer"} {
		p.Links.V["systemd:harbor-"+p.Owner+"-"+unit] = "exclusive"
	}
	p.Settings.V["interactive"] = "postgres"
	p.Settings.V["migrate"] = "./app migrate --force"
	return p, nil
}

func QueueGoSite(ctx context.Context, s models.Server, spec models.Plan, dir, revision string, agent bool) (int64, error) {
	if spec.ServerID != s.ID || spec.Kind != "Laravel Go + PostgreSQL" || !spec.TLS || !shaPattern.MatchString(revision) {
		return 0, errors.New("Check the selected PostgreSQL site and revision")
	}
	spec.Kind = "Laravel Go"
	spec.Workers = 1
	spec.Scheduler = true
	spec.Instances = 1
	p, err := PostgresProject(spec)
	if err != nil {
		return 0, err
	}
	p.Settings.V["checkout"] = dir
	p.Settings.V["trigger"] = "none"
	if services.From(ctx).Administrator.Status(s) != "unlocked" {
		return 0, services.ErrLocked
	}
	head, err := services.CheckoutRevision(ctx, p)
	if err != nil || head != revision {
		return 0, errors.New("Verify checkout and published revision")
	}
	var id int64
	err = db.Transaction(ctx, func(ctx context.Context) error {
		old, e := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if e != nil {
			return e
		}
		for _, existing := range old {
			if existing.Domain == p.Domain || existing.Root == p.Root || existing.Owner == p.Owner {
				return errors.New("Website, owner or root already in use")
			}
		}
		if e = model.Create(ctx, &p); e != nil {
			return e
		}
		cfg := maps.Clone(p.Settings.V)
		cfg["initiator"] = "Harbor"
		if agent {
			cfg["initiator"] = "Codex"
		}
		cfg["approvedScope"] = models.PlanDigest(s, p, "release")
		cfg["expectedRevision"] = head
		cfg["initial"] = "yes"
		token := make([]byte, 16)
		rand.Read(token)
		id, e = QueueDeployment(ctx, p, hex.EncodeToString(token), cfg, "")
		return e
	})
	return id, err
}
