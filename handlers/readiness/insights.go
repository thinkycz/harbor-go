package readiness

import (
	"app/actions"
	"app/models"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Finding struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Action string `json:"nextAction"`
	URL    string `json:"url"`
}
type Incident struct {
	Resource string   `json:"resource"`
	Evidence []string `json:"evidence"`
	Cause    string   `json:"possibleCause"`
	Action   string   `json:"nextAction"`
	URL      string   `json:"url"`
}
type Progress struct {
	Routes       int  `json:"routes"`
	Hours        int  `json:"hours"`
	Active       bool `json:"active"`
	Renewed      int  `json:"renewed"`
	Certificates int  `json:"certificates"`
	Archives     int  `json:"archives"`
	Sites        int  `json:"sites"`
}
type Insights struct {
	Attention   []Finding  `json:"attention"`
	Maintenance []Finding  `json:"maintenance"`
	Incidents   []Incident `json:"incidents"`
	Progress    Progress   `json:"progress"`
}

func (r *Report) analyze(s models.Server, rows []models.Observation, inv map[string][]models.Resource, monitor models.Resource, now time.Time) {
	x := &r.Insights
	base := fmt.Sprintf("/servers/%d", s.ID)
	health := base + "?tab=handover"
	x.Progress = Progress{Routes: r.Observation.Routes, Hours: r.Observation.HealthyHours, Active: r.Observation.Active, Certificates: len(r.Renewals), Sites: len(r.Recovery)}
	for _, c := range r.Renewals {
		if c.Passed {
			x.Progress.Renewed++
		}
	}
	for _, b := range r.Recovery {
		if b.Key && b.Readable && b.Verified != "" {
			x.Progress.Archives++
		} else {
			msg := "Restore test pending."
			switch {
			case !b.Readable:
				msg = "Backup folder unavailable."
			case b.Latest == nil:
				msg = "No local archive."
			case b.Failed:
				msg = "The most recent restore test failed. Review Activity before retrying."
			case !b.Key:
				msg = "Recovery key unavailable."
			}
			x.Attention = append(x.Attention, Finding{b.Domain, msg, "Review backups", base + "/backups"})
		}
		if b.Latest != nil && now.Sub(*b.Latest) > 7*24*time.Hour {
			x.Maintenance = append(x.Maintenance, Finding{b.Domain, "Latest local backup is over a week old.", "Review backup schedule", base + "/backups"})
		}
	}
	for _, g := range r.Groups {
		if g.ID == 0 {
			continue
		}
		for _, c := range g.Checks {
			if c.Passed || c.Status == "unknown" {
				continue
			}
			url := fmt.Sprintf("/projects/%d", g.ID)
			switch c.Key {
			case "database":
				x.Attention = append(x.Attention, Finding{g.Name, "Database permissions need verification for this release.", "Review permissions", url + "?tab=databases"})
			case "recovery":
				x.Maintenance = append(x.Maintenance, Finding{g.Name, c.Detail, "Review releases", url + "?tab=deployments"})
			case "resources":
				if !slices.ContainsFunc(g.Checks, func(check Check) bool { return check.Key == "database" && !check.Passed }) {
					x.Maintenance = append(x.Maintenance, Finding{g.Name, "Check persistent storage, workers and scheduled tasks for the current release.", "Review services", url + "?tab=services"})
				}
			case "independent":
				x.Maintenance = append(x.Maintenance, Finding{g.Name, "Check whether another system can deploy this site automatically.", "Review evidence", health})
			case "monitor", "serviceCoverage":
				x.Attention = append(x.Attention, Finding{g.Name, c.Detail, "Compare monitoring", base + "?tab=monitoring"})
			}
		}
	}
	for _, v := range inv["maintenance"] {
		n, _, _ := strings.Cut(v["state"], " ")
		count, _ := strconv.Atoi(n)
		if v["name"] == "System restart" && v["state"] == "Requested" || v["name"] == "Package upgrades" && count > 0 {
			x.Maintenance = append(x.Maintenance, Finding{v["name"], v["state"], "Review maintenance", base + "?tab=maintenance"})
		}
	}
	for _, v := range inv["certificates"] {
		days, e := strconv.Atoi(v["days"])
		if e == nil && days >= 0 && days <= 30 || v["renewalFailure"] != "" {
			detail := "Renewal failed. Check the last attempt."
			if v["renewalFailure"] == "" {
				detail = fmt.Sprintf("Certificate expires in %d days. Check scheduled renewal.", days)
			}
			x.Maintenance = append(x.Maintenance, Finding{v["domains"], detail, "Check renewal", base + "?tab=certificates"})
		}
	}
	var history [][]float64
	if json.Unmarshal([]byte(monitor["history"]), &history) == nil && len(history) > 1 {
		end := history[len(history)-1]
		for _, start := range history {
			if len(start) < 4 || len(end) < 4 || end[0]-start[0] > 86400 {
				continue
			}
			if end[0]-start[0] >= 3600 && end[1]-start[1] >= 5 {
				x.Maintenance = append(x.Maintenance, Finding{"Disk usage growing", fmt.Sprintf("%.0f%% to %.0f%% over %.1f hours. Check logs and backup space.", start[1], end[1], (end[0]-start[0])/3600), "Review capacity", base + "?tab=maintenance"})
			}
			break
		}
	}
	for _, v := range inv["systemd"] {
		count, _ := strconv.Atoi(v["restarts"])
		if count >= 3 {
			x.Maintenance = append(x.Maintenance, Finding{v["name"], fmt.Sprintf("%d automatic restarts recorded by systemd.", count), "Review service logs", base + "?tab=services"})
		}
	}
	for _, issue := range actions.Attention(rows, now) {
		url := base + "?tab=" + issue.Tab
		if issue.Severity == "needs_confirmation" {
			x.Attention = append(x.Attention, Finding{issue.Check, issue.Detail, issue.Next, url})
			continue
		}
		if issue.Severity != "warning" && issue.Severity != "critical" {
			continue
		}
		key := issue.Check
		for _, b := range r.Recovery {
			if slices.Contains(strings.Fields(issue.Check), b.Domain) || strings.HasPrefix(issue.Check, "https://"+b.Domain+"/") {
				key = b.Domain
				break
			}
		}
		cause := map[string]string{"services": "A stopped service or worker can interrupt requests and jobs.", "certificates": "Renewal or certificate activation may have failed.", "maintenance": "Storage growth may limit writes.", "monitoring": "Check the response, certificate and upstream service together."}[issue.Tab]
		if cause == "" {
			cause = "Check connectivity and inventory freshness first."
		}
		idx := slices.IndexFunc(x.Incidents, func(v Incident) bool { return v.Resource == key })
		if idx < 0 {
			x.Incidents = append(x.Incidents, Incident{key, nil, cause, issue.Next, url})
			idx = len(x.Incidents) - 1
		}
		item := &x.Incidents[idx]
		if !slices.Contains(item.Evidence, issue.Detail) {
			item.Evidence = append(item.Evidence, issue.Detail)
		}
		x.Attention = append(x.Attention, Finding{issue.Check, issue.Detail, issue.Next, url})
	}
}
