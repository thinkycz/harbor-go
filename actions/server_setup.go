package actions

import (
	"app/models"
	"app/services"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed remote/software.py
var softwareScript string

type ServerSetup struct {
	previous int64
	identity string
	Software string `json:"software"`
	Timezone string `json:"timezone"`
	Port     string `json:"port"`
	Boot     string `json:"boot"`
	Summary  string `json:"summary"`
	Digest   string `json:"digest"`
}
type setupResult struct {
	Digest, Summary, Error   string
	Reboot, Monitor, Pending bool
}

func setupRemote(ctx context.Context, s models.Server, p ServerSetup) (setupResult, error) {
	var result setupResult
	raw, _ := json.Marshal(p)
	out, e := services.From(ctx).Administrator.Run(ctx, s, []byte(fmt.Sprintf("import json\nargs=json.loads(%q)\n", raw)+softwareScript), nil)
	if e != nil {
		return result, e
	}
	if json.Unmarshal(out, &result) != nil || result.Error != "" {
		return result, errors.New("Unable to verify packages or fresh host. Check installed workloads, firewall and package indexes")
	}
	return result, nil
}

func ServerHistory(ctx context.Context, id int64) ([]models.ServerProvision, error) {
	return model.Query[models.ServerProvision]().WhereEq("server_id", id).OrderByDesc("id").Limit(20).Get(ctx)
}
func lastSetup(ctx context.Context, id int64) (int64, error) {
	rows, err := model.Query[models.ServerProvision]().WhereEq("server_id", id).OrderByDesc("id").Limit(1).Get(ctx)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	return rows[0].ID, nil
}

func PlanSetup(ctx context.Context, s models.Server, software, zone string) (ServerSetup, error) {
	var p ServerSetup
	if zone == "" {
		zone = "UTC"
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$`).MatchString(zone) || zone == "Local" {
		return p, errors.New("Choose an IANA timezone")
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return p, err
	}
	f, e := services.FreshProbe(ctx, s)
	if e != nil {
		return p, e
	}
	p = ServerSetup{Software: software, Timezone: zone, Port: f.Port, Boot: f.Boot}
	p.identity = services.SessionScope(s)
	p.previous, e = lastSetup(ctx, s.ID)
	if e != nil {
		return p, e
	}
	host := fmt.Sprintf("%s · %s %s %s · SSH %s · %s KiB available · %s KiB RAM\n", s.Name, f.Distribution, f.Version, f.Arch, p.Port, f.Disk, f.Memory)
	if software == "" {
		projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if err != nil || len(projects) > 0 {
			return p, errors.New("Use existing server management for a host with websites")
		}
		history, err := model.Query[models.ServerProvision]().WhereEq("server_id", s.ID).WhereIn("stage", []string{"refresh", "base", "recover", "reboot"}).OrderByDesc("id").Limit(1).Get(ctx)
		if err != nil {
			return p, err
		}
		p.Software = "refresh"
		for _, prev := range history {
			if prev.Identity != services.SessionScope(s) {
				return p, errors.New("Server identity changed. Review the saved connection")
			}
			if prev.Status != "success" && prev.Stage == "refresh" {
				break
			}
			if prev.Status != "success" {
				p.Software = "recover"
				if prev.Stage == "reboot" && f.Boot == prev.Spec.V["boot"] {
					return p, errors.New("Reboot has not been verified. Inspect the host before resuming")
				}
				break
			}
			switch prev.Stage {
			case "base", "recover", "reboot":
				if prev.Spec.V["reboot"] == "yes" && prev.Spec.V["boot"] != p.Boot {
					p.Software = "recover"
				} else if prev.Spec.V["reboot"] == "yes" {
					p.Software = "reboot"
				} else {
					return p, errors.New("Base provisioning already complete")
				}
			case "refresh":
				p.Software = "base"
			default:
				continue
			}
			break
		}
		if f.Bootstrap {
			p.Software = "bootstrap"
			p.Summary = host + "Check for existing workloads. Refresh packages and install Python 3 and sudo."
			if s.RemoteUser == "root" {
				p.Summary += " Create harboradmin with the root account’s authorized SSH keys and a new sudo password. Keep initial access until verified."
			}
			return p, nil
		}
	} else if !regexp.MustCompile(`^(mysql|postgresql|redis|go|composer|node|node-22|node-24|pnpm|yarn|yarn-modern|php8\.[0-9](-(gd|redis|pgsql|soap|gmp|ldap|imagick))?)$`).MatchString(software) {
		return p, errors.New("Unsupported software selection")
	}
	res, e := setupRemote(ctx, s, p)
	if e != nil {
		return p, e
	}
	if res.Pending {
		p.Software = "base"
		res, e = setupRemote(ctx, s, p)
		if e != nil {
			return p, e
		}
	}
	p.Summary = host + p.Software + " · " + res.Summary
	p.Digest = res.Digest
	return p, nil
}

var setupBusy sync.Map

func ApplySetup(ctx context.Context, s models.Server, p ServerSetup) (message string, err error) {
	if _, busy := setupBusy.LoadOrStore(s.ID, true); busy {
		return "", ErrBusy
	}
	defer setupBusy.Delete(s.ID)
	current, e := model.Find[models.Server](ctx, s.ID)
	if e != nil || p.identity != services.SessionScope(current) || p.identity != services.SessionScope(s) {
		return "", errors.New("Server identity changed. Prepare a new plan")
	}
	previous, e := lastSetup(ctx, s.ID)
	if e != nil || previous != p.previous {
		return "", errors.New("Another setup ran. Prepare a new plan")
	}
	f, e := services.FreshProbe(ctx, s)
	if e != nil || f.Boot != p.Boot || f.Port != p.Port {
		return "", errors.New("Server changed. Prepare a new plan")
	}
	now := date.Now(ctx)
	op := models.Operation{ServerID: s.ID, Kind: "Server setup", Target: s.Name, StartedAt: &now, Status: "running"}
	row := models.ServerProvision{ServerID: s.ID, Stage: p.Software, Status: "running", Identity: services.SessionScope(s), Spec: db.NewJSON(models.Resource{"timezone": p.Timezone, "digest": p.Digest, "summary": p.Summary, "boot": p.Boot})}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if e := model.Create(ctx, &op); e != nil {
			return e
		}
		row.OperationID = op.ID
		return model.Create(ctx, &row)
	})
	if err != nil {
		return "", err
	}
	services.LinkOperation(ctx, op.ID)
	stage := func(name string) {
		services.Stage(ctx, name)
		op.Steps.V = append(op.Steps.V, models.Step{Name: name, At: date.Now(ctx), Status: "running"})
	}
	defer func() {
		end := date.Now(ctx)
		op.FinishedAt = &end
		op.Status = "success"
		if err != nil {
			op.Status = "unknown"
			message = "Setup unconfirmed. Verify the remote state before resuming."
		}
		row.Status = op.Status
		op.Summary = message
		for i := range op.Steps.V {
			op.Steps.V[i].Status = op.Status
		}
		save := context.WithoutCancel(ctx)
		err = errors.Join(err, model.Save(save, &op), model.Save(save, &row))
	}()
	stage("Verify SSH identity and apply reviewed " + p.Software + " setup")
	if p.Software == "bootstrap" {
		next, e := services.Bootstrap(ctx, s)
		if e != nil {
			return "", e
		}
		if next.RemoteUser != s.RemoteUser {
			if e = model.Save(ctx, &next); e != nil {
				return "", e
			}
		}
		return "Administrator verified. Continue to review package indexes.", nil
	}
	r, e := setupRemote(ctx, s, p)
	if e != nil {
		return "", e
	}
	if r.Pending {
		return "", errors.New("Setup changed. Review prerequisites again")
	}
	switch p.Software {
	case "refresh":
		return "Package indexes refreshed. Continue to review base software.", nil
	case "reboot":
		services.From(ctx).Administrator.LockServer(s)
		stage("Wait for a new boot identity")
		for i := 0; i < 36; i++ {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(5 * time.Second):
			}
			if probe, e := services.FreshProbe(ctx, s); e == nil && probe.Boot != p.Boot {
				break
			}
			if i == 35 {
				return "", errors.New("Reboot unverified")
			}
		}
	case "base", "recover":
		stage("Verify independent SSH access and enable local monitoring")
		if _, e = services.FreshProbe(ctx, s); e != nil {
			return "", e
		}
		if p.Software == "base" {
			if _, e = setupRemote(ctx, s, ServerSetup{Software: "confirm-access", Digest: p.Digest}); e != nil {
				return "", e
			}
		}
		if !r.Monitor {
			if e = services.From(ctx).Administrator.ApplyBaseMonitor(ctx, s); e != nil {
				return "", e
			}
		}
		if r.Reboot {
			row.Spec.V["reboot"] = "yes"
			return "Base installed. Review the required reboot separately.", nil
		}
	}
	stage("Refresh server inventory")
	if _, e = QueueScan(ctx, s); e != nil {
		return "", e
	}
	return strings.ToUpper(p.Software[:1]) + p.Software[1:] + " verified. Refreshing inventory.", nil
}
