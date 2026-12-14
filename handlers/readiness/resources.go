package readiness

import (
	"app/models"
	"path"
	"slices"
	"strings"
)

func staticOnly(p models.Project, live models.Resource, inv map[string][]models.Resource) bool {
	if p.Kind != "Static site" || live["type"] != p.Kind || live["current"] != p.Settings.V["current"] || live["owner"] != p.Owner || live["review"] != "" || live["environment"] != "Missing" || live["storage"] != "Missing" || len(live["staticTree"]) != 64 || p.Settings.V["sqlite"] != "" {
		return false
	}
	for _, kind := range []string{"systemd", "supervisor", "systemCron"} {
		if len(inv[kind]) == 0 {
			return false
		}
		for _, item := range inv[kind] {
			dir := strings.TrimSuffix(item["directory"], "/")
			if dir == p.Root || strings.HasPrefix(dir, p.Root+"/") {
				return false
			}
		}
	}
	for _, v := range inv["nginx"] {
		if slices.Contains(strings.Fields(v["domains"]), p.Domain) && v["state"] == "Enabled" && v["root"] == p.Root+"/current" && v["php"] == "" && v["review"] == "" {
			return true
		}
	}
	return false
}

func (g *Group) resources(p models.Project, live, monitor models.Resource, inv map[string][]models.Resource, policy models.ProjectReview, active bool) {
	c := &g.Checks[len(g.Checks)-1]
	if c.Key != "resources" || c.Passed || live["current"] == "" || p.Settings.V["current"] != live["current"] || live["owner"] != p.Owner {
		return
	}
	if live["staticOnly"] == "yes" {
		c.Passed = true
		c.Manual = false
		c.Detail = "Static site without local application services."
		return
	}
	storage := live["storage"]
	if live["storagePresent"] != "yes" || !path.IsAbs(storage) || path.Clean(storage) != storage || strings.HasPrefix(storage, live["current"]+"/") || !active || len(inv["supervisor"]) == 0 || len(inv["systemCron"]) == 0 {
		return
	}
	for _, v := range g.Checks {
		if !v.Passed && slices.Contains([]string{"release", "database", "schedulePolicy", "serviceCoverage", "route"}, v.Key) {
			return
		}
	}
	detail := "Persistent storage and current release verified."
	if p.Kind == "Laravel PHP" {
		if policy.State == "active" {
			if !slices.Contains(strings.Fields(monitor["schedulerNames"]), path.Base(p.Root)) {
				return
			}
			detail += " Scheduler heartbeat is current."
		} else if policy.State == "inactive" {
			detail += " Scheduler intentionally inactive."
		} else {
			return
		}
		for _, worker := range inv["supervisor"] {
			dir := strings.TrimSuffix(worker["directory"], "/")
			if dir != p.Root && dir != p.Root+"/current" {
				continue
			}
			if worker["owner"] != p.Owner || worker["state"] != "RUNNING" || !slices.Contains(strings.Fields(monitor["workerNames"]), worker["name"]) {
				return
			}
			detail += " Monitored worker running."
		}
	} else if p.Kind == "Laravel Go" && p.Settings.V["interactive"] == "postgres" {
		worker, schedule := false, false
		for _, unit := range inv["systemd"] {
			if unit["owner"] != p.Owner {
				continue
			}
			switch unit["name"] {
			case "harbor-" + p.Owner + "-worker-0.service":
				worker = unit["state"] == "active"
			case "harbor-" + p.Owner + "-schedule.service":
				schedule = unit["lastExit"] != "" && unit["result"] == "success"
			}
		}
		if !worker || !schedule {
			return
		}
		detail += " Managed worker active and last scheduler run successful."
	} else {
		return
	}
	c.Passed = true
	c.Manual = false
	c.Detail = detail + " Job completion inside the application is a separate check."
}
