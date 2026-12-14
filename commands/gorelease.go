package commands

import (
	"app/actions"
	"app/models"
	"app/services"
	"context"
	"errors"
	"flag"
	"fmt"
	"go.laravel.com/console"
	"go.laravel.com/model"
	"os/exec"
	"regexp"
	"strings"
)

type GoRelease struct {
	server                            int64
	owner, domain, branch, mode, name string
}

func (*GoRelease) Name() string { return "project:go" }
func (*GoRelease) Description() string {
	return "Deploy a Laravel Go checkout with local PostgreSQL via interactive sudo"
}
func (a *GoRelease) Flags(f *flag.FlagSet) {
	f.Int64Var(&a.server, "server", 0, "Saved server")
	f.StringVar(&a.owner, "owner", "", "Dedicated Linux and PostgreSQL user")
	f.StringVar(&a.name, "name", "", "Display name")
	f.StringVar(&a.domain, "domain", "", "Exact DNS name")
	f.StringVar(&a.branch, "branch", "main", "Branch at origin")
	f.StringVar(&a.mode, "mode", "deploy", "check, deploy, rollback, backup, verify, monitor, renewal or rotate")
}
func (a *GoRelease) Run(ctx context.Context, c *console.Console) error {
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	if a.name == "" {
		a.name = a.owner
	}
	git := func(args ...string) string {
		b, e := exec.CommandContext(ctx, "git", args...).Output()
		if e != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	spec := models.Plan{ServerID: s.ID, Name: a.name, Owner: a.owner, Domain: a.domain, Root: "/var/www/" + a.owner + "/" + a.owner, Kind: "Laravel Go", Repo: git("remote", "get-url", "origin"), Branch: a.branch, TLS: true, Workers: 1, Instances: 1, Scheduler: true}
	p, err := actions.PostgresProject(spec)
	if err != nil {
		return err
	}
	existing, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
	if err != nil {
		return err
	}
	for _, old := range existing {
		if old.Owner == p.Owner || old.Domain == p.Domain || old.Root == p.Root {
			if old.Root != p.Root || old.Domain != p.Domain || old.Repo != p.Repo || old.Settings.V["interactive"] != "postgres" {
				return errors.New("conflict with existing project")
			}
			p = old
		}
	}
	if !regexp.MustCompile("^(check|deploy|backup|verify|monitor|renewal|rollback|rotate)$").MatchString(a.mode) {
		return errors.New("invalid mode")
	}
	rev := git("rev-parse", "HEAD")
	if !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(rev) {
		return errors.New("run from a Git checkout")
	}
	if a.mode == "deploy" || a.mode == "check" {
		ref := "refs/heads/" + a.branch
		if git("ls-remote", "origin", ref) != rev+"\t"+ref {
			return errors.New("HEAD must match the published branch")
		}
	} else if p.ID == 0 {
		return errors.New("deploy the project first")
	}
	c.Line(fmt.Sprintf("%s · %s · %s · %s", a.mode, s.Name, p.Domain, rev))
	if a.mode == "check" {
		return nil
	}
	err = services.GoRelease(ctx, services.Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}, p.Owner, p.Domain, rev, a.mode)
	if err == nil && p.ID == 0 {
		err = model.Create(ctx, &p)
	}
	if err != nil && regexp.MustCompile("^[a-z_]+ line [0-9]+ exit [0-9]+:").MatchString(err.Error()) {
		rev += " · " + strings.SplitN(err.Error(), ":", 2)[0]
	}
	return recordJob(ctx, s, "Go "+a.mode+" · "+p.Domain, []models.Resource{{"name": "Checkout", "detail": rev}}, err)
}
