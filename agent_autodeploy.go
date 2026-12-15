package main

import (
	"app/actions"
	"app/models"
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

func autoBlocked(reason string) object {
	return object{"status": "blocked", "nextAction": reason}
}

type autoTarget struct {
	server, project, provision int64
	domain                     string
}

// A different branch at the same destination is a conflict, not a new site.
func matchDestination(a toolArgs, spec models.Plan, projects []models.Project, drafts []models.Provision) (autoTarget, bool) {
	var matches []autoTarget
	for _, p := range projects {
		if a.Server != 0 && a.Server != p.ServerID || spec.Domain != "" && spec.Domain != p.Domain {
			continue
		}
		if actions.SameRepository(p.Repo, spec.Repo) && p.Branch == spec.Branch {
			matches = append(matches, autoTarget{server: p.ServerID, project: p.ID, domain: p.Domain})
		} else if spec.Domain != "" || p.Root == spec.Root {
			return autoTarget{}, false
		}
	}
	for _, draft := range drafts {
		p := draft.Spec.V
		if draft.Status == "complete" || a.Server != 0 && a.Server != draft.ServerID || spec.Domain != "" && spec.Domain != p.Domain {
			continue
		}
		if actions.SameRepository(p.Repo, spec.Repo) && p.Branch == spec.Branch {
			matches = append(matches, autoTarget{server: draft.ServerID, provision: draft.ID, domain: p.Domain})
		} else if spec.Domain != "" || p.Root == spec.Root {
			return autoTarget{}, false
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return autoTarget{server: a.Server, domain: spec.Domain}, len(matches) == 0
}

func dnsServer(ctx context.Context, domain string, servers []models.Server) int64 {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", domain)
	if err != nil {
		return 0
	}
	var id int64
	for _, s := range servers {
		hosts, e := net.DefaultResolver.LookupNetIP(ctx, "ip", s.Host)
		if e != nil {
			return 0
		}
		for _, ip := range hosts {
			if slices.Contains(ips, ip) {
				if id != 0 && id != s.ID {
					return 0
				}
				id = s.ID
			}
		}
	}
	return id
}

// Keep private routes out of anonymous monitoring.
func previewMonitoring(p models.Project, public bool) object {
	var units []string
	for link, ownership := range p.Links.V {
		kind, unit, ok := strings.Cut(link, ":")
		if !ok || ownership != "exclusive" || (kind != "systemd" && kind != "managed") || !strings.HasPrefix(unit, "harbor-"+p.Owner+"-") || !strings.HasSuffix(unit, ".service") {
			continue
		}
		units = append(units, unit)
	}
	slices.Sort(units)
	checks := object{"services": units, "renewals": []string{p.Domain}}
	if public && p.Settings.V["health"] == "/up" {
		checks["routes"] = object{"https://" + p.Domain + "/up": 200}
	}
	patch, _ := json.Marshal(checks)
	return object{"tool": "plan_monitoring_patch", "arguments": object{"serverId": p.ServerID, "configuration": string(patch)}}
}

func autoResume(a toolArgs) object {
	args := object{"serverId": a.Server, "domain": a.Domain, "path": a.Path}
	if a.PrivatePreview {
		args["privatePreview"] = true
	}
	return object{"tool": "plan_autodeploy", "arguments": args}
}

func planAutodeploy(ctx context.Context, a toolArgs) (object, error) {
	if a.Server < 0 {
		return nil, unavailable
	}
	d, detectionErr := actions.Detect(a.Path, a.Server, a.Domain)
	if detectionErr != nil && detectionErr != actions.ErrPackageManagerConflict {
		return nil, detectionErr
	}
	projects, err := model.Query[models.Project]().Get(ctx)
	if err != nil {
		return nil, unavailable
	}
	drafts, err := model.Query[models.Provision]().Get(ctx)
	if err != nil {
		return nil, unavailable
	}
	target, ok := matchDestination(a, d.Spec, projects, drafts)
	if !ok {
		return autoBlocked("Conflicting website or draft. Check the repository, branch, domain and server mapping."), nil
	}
	if target.project != 0 {
		dep, e := model.Query[models.Deployment]().WhereEq("project_id", target.project).OrderByDesc("id").First(ctx)
		if e != nil && !db.IsNotFound(e) {
			return nil, unavailable
		}
		if e == nil && dep.Status != "success" {
			return object{"status": dep.Status, "projectId": target.project, "operationId": dep.OperationID, "nextAction": "Inspect get_operation before another release. Do not replay an uncertain write."}, nil
		}
		if e == nil && dep.Revision == d.Revision {
			return callAgent(ctx, "verify_project", toolArgs{Project: target.project})
		}
		out, e := callAgent(ctx, "plan_deployment", toolArgs{Project: target.project, Candidate: d.Revision})
		if e == nil {
			out["projectId"] = target.project
			out["serverId"] = target.server
		}
		return out, e
	}
	if detectionErr != nil {
		return nil, detectionErr
	}
	if target.domain == "" {
		return autoBlocked("No domain in the request, saved websites, pending setups or harbor.yaml. Supply the intended hostname."), nil
	}
	if target.server == 0 {
		servers, e := model.Query[models.Server]().Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		target.server = dnsServer(ctx, target.domain, servers)
		if target.server == 0 {
			return autoBlocked("DNS does not identify a unique registered server. Check DNS or supply serverId."), nil
		}
	}
	s, err := model.Find[models.Server](ctx, target.server)
	if err != nil {
		return nil, unavailable
	}
	a.Server, a.Domain, a.Provision = s.ID, target.domain, target.provision
	if a.Provision != 0 {
		draft, e := model.Find[models.Provision](ctx, a.Provision)
		if e != nil || draft.ServerID != s.ID {
			return nil, unavailable
		}
		op, e := model.Find[models.Operation](ctx, draft.OperationID)
		if e != nil {
			return nil, unavailable
		}
		p := draft.Spec.V
		if op.Status != "waiting" || draft.Status != "finish" || p.Revision != d.Revision {
			return object{"status": "review_required", "provisionId": draft.ID, "operationId": op.ID, "nextAction": "Inspect get_provision_status and the pinned revision before continuing."}, nil
		}
		a.Environment, a.PHP, a.Profile, a.Mailpit, a.Meilisearch = p.Environment, p.PHP, p.Profile, &p.Mailpit, &p.Meilisearch
		a.siteName = p.Name
		d, err = agentSite(ctx, a, s)
		if err == nil && d.Spec != p {
			return autoBlocked("The checkout no longer matches the prepared site. Review the saved configuration."), nil
		}
	} else {
		d, err = actions.DetectDefaults(ctx, a.Path, s, a.Domain)
		if a.PrivatePreview {
			if d.Spec.Profile != actions.ProductionProfile {
				return autoBlocked("Private previews require the Laravel production profile."), nil
			}
			d.Spec.PublicPreview = false
		}
		a.siteName = d.Spec.Name
		a.Environment, a.PHP, a.Profile, a.Mailpit, a.Meilisearch = d.Spec.Environment, d.Spec.PHP, d.Spec.Profile, &d.Spec.Mailpit, &d.Spec.Meilisearch
	}
	if err != nil {
		return nil, err
	}
	if !actions.ValidSite(d.Spec) {
		return autoBlocked("Check the detected domain, repository and runtime settings."), nil
	}
	resume := autoResume(a)
	var out object
	if d.CompatibilityStatus() == "ready" {
		out, err = callAgent(ctx, "plan_provision", a)
	} else {
		out = compatibilityResponse(a, d)
		out["resume"] = resume
		if d.CompatibilityStatus() == "requires_configuration" {
			for _, req := range d.Compatibility {
				if req.State != "missing" || req.Install == "" {
					continue
				}
				if strings.HasPrefix(req.Install, "start-php") {
					out, err = callAgent(ctx, "plan_runtime_action", toolArgs{Server: s.ID, PHP: d.Spec.PHP, Action: "start", Path: a.Path, Domain: a.Domain, PrivatePreview: a.PrivatePreview})
				} else {
					out, err = callAgent(ctx, "plan_software_install", toolArgs{Server: s.ID, Software: req.Install, Path: a.Path, Domain: a.Domain, PrivatePreview: a.PrivatePreview})
				}
				if err == nil {
					out["prerequisite"] = req.Name
					out["requirements"] = d.Compatibility
					out["resume"] = resume
				}
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	out["serverId"], out["detection"], out["autodeploy"] = s.ID, d, resume
	if a.Provision != 0 {
		out["provisionId"] = a.Provision
	}
	return out, nil
}
