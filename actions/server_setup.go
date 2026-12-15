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
	progress func(string) error
	hostKeys string
	previous int64
	identity string
	Report   bool   `json:"progress,omitempty"`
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
	p.Report = p.progress != nil
	raw, _ := json.Marshal(p)
	var done bool
	read := func(line string, ask, hidden bool) ([]byte, error) {
		if ask || done || len(line) > 1<<20 {
			return nil, services.ErrSessionLost
		}
		var event struct{ Stage string }
		if json.Unmarshal([]byte(line), &event) != nil {
			return nil, services.ErrSessionLost
		}
		if event.Stage != "" {
			if p.progress == nil || !regexp.MustCompile(`^[a-zA-Z ,]{1,100}$`).MatchString(event.Stage) {
				return nil, services.ErrSessionLost
			}
			return nil, p.progress(event.Stage)
		}
		done = true
		return nil, json.Unmarshal([]byte(line), &result)
	}
	_, e := services.From(ctx).Administrator.Run(ctx, s, []byte(fmt.Sprintf("import json\nargs=json.loads(%q)\n", raw)+softwareScript), read)
	if e != nil {
		return result, e
	}
	if !done || result.Error != "" || result.Summary == "" {
		if result.Error != "" && len(result.Error) < 200 && !strings.ContainsAny(result.Error, "\r\n") {
			return result, errors.New(result.Error)
		}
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
	probe := services.FreshProbe
	if software != "" {
		probe = services.SoftwareProbe
	}
	f, e := probe(ctx, s)
	if e != nil {
		return p, e
	}
	p = ServerSetup{Software: software, Timezone: zone, Port: f.Port, Boot: f.Boot}
	p.hostKeys = f.HostKeys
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
			if prev.Identity != models.ConnectionDigest(s, models.Project{}, "sudo") || prev.Spec.V["hostKeys"] != "" && prev.Spec.V["hostKeys"] != f.HostKeys {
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
	} else if !regexp.MustCompile(`^(start-php8\.[0-9]-fpm|mysql|postgresql|redis|go|go-1\.27\.5|composer|node|node-22|node-24|pnpm|yarn|yarn-modern|php8\.[0-9](-(fpm|gd|redis|xml|mbstring|zip|mysql|pgsql|soap|gmp|ldap|imagick))?)$`).MatchString(software) {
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
	probe := services.SoftwareProbe
	switch p.Software {
	case "base", "bootstrap", "refresh", "recover", "reboot":
		probe = services.FreshProbe
	}
	f, e := probe(ctx, s)
	if e != nil || f.Boot != p.Boot || f.Port != p.Port || f.HostKeys != p.hostKeys {
		return "", errors.New("Server changed. Prepare a new plan")
	}
	now := date.Now(ctx)
	op := models.Operation{ServerID: s.ID, Kind: "Server setup", Target: s.Name, StartedAt: &now, Status: "running"}
	row := models.ServerProvision{ServerID: s.ID, Stage: p.Software, Status: "running", Identity: models.ConnectionDigest(s, models.Project{}, "sudo"), Spec: db.NewJSON(models.Resource{"hostKeys": p.hostKeys, "timezone": p.Timezone, "digest": p.Digest, "summary": p.Summary, "boot": p.Boot})}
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
	finishStep := func(status string) {
		if n := len(op.Steps.V); n > 0 {
			last := &op.Steps.V[n-1]
			last.Status = status
			last.Detail = "Finished " + date.Now(ctx).UTC().Format(time.RFC3339)
		}
	}
	stage := func(name string) error {
		finishStep("success")
		services.Stage(ctx, name)
		op.Steps.V = append(op.Steps.V, models.Step{Name: name, At: date.Now(ctx), Status: "running"})
		row.Spec.V["step"] = name
		return db.Transaction(ctx, func(ctx context.Context) error {
			if e := model.Save(ctx, &op); e != nil {
				return e
			}
			return model.Save(ctx, &row)
		})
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
		finishStep(op.Status)
		if err != nil {
			row.Spec.V["recovery"] = "Check the last recorded step and remote state. Review the remaining changes before continuing."
		}
		save := context.WithoutCancel(ctx)
		err = errors.Join(err, model.Save(save, &op), model.Save(save, &row))
	}()
	if e = stage("Verify SSH identity and apply reviewed " + p.Software + " setup"); e != nil {
		return "", e
	}
	p.progress = stage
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
		if e = stage("Wait for a new boot identity and verify base services"); e != nil {
			return "", e
		}
		for i := 0; i < 36; i++ {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(5 * time.Second):
			}
			if probe, e := services.FreshProbe(ctx, s); e == nil && probe.Boot != p.Boot && probe.HostKeys == p.hostKeys && probe.Port == p.Port && services.VerifyBoot(ctx, s) == nil {
				break
			}
			if i == 35 {
				return "", errors.New("Reboot unverified")
			}
		}
	case "base", "recover":
		if e = stage("Verify independent SSH access"); e != nil {
			return "", e
		}
		if probe, err := services.FreshProbe(ctx, s); err != nil || probe.HostKeys != p.hostKeys || probe.Port != p.Port || probe.Boot != p.Boot {
			return "", errors.New("Independent SSH verification failed. Check access recovery before retrying")
		}
		if p.Software == "base" {
			if _, e = setupRemote(ctx, s, ServerSetup{Software: "confirm-access", Digest: p.Digest, Port: p.Port}); e != nil {
				return "", e
			}
		}
		if e = stage("Confirm local monitoring and server readiness"); e != nil {
			return "", e
		}
		if !r.Monitor {
			if e = services.From(ctx).Administrator.ApplyBaseMonitor(ctx, s); e != nil {
				return "", e
			}
		}
		if _, e = setupRemote(ctx, s, ServerSetup{Software: "verify-base", Port: p.Port}); e != nil {
			return "", e
		}
		if r.Reboot {
			row.Spec.V["reboot"] = "yes"
			return "Base installed. Review the required reboot separately.", nil
		}
	}
	if e = stage("Refresh server inventory"); e != nil {
		return "", e
	}
	if _, e = QueueScan(ctx, s); e != nil {
		return "", e
	}
	return strings.ToUpper(p.Software[:1]) + p.Software[1:] + " verified. Refreshing inventory.", nil
}
