package readiness

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

type Check struct {
	Status        string `json:"status"`
	EvidenceScope string `json:"evidenceScope,omitempty"`
	Key           string `json:"key"`
	Label         string `json:"label"`
	Passed        bool   `json:"passed"`
	Manual        bool   `json:"manual"`
	Detail        string `json:"detail"`
}
type Group struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Scope  string  `json:"scope"`
	Checks []Check `json:"checks"`
}
type Report struct {
	Insights     Insights    `json:"insights"`
	Status       string      `json:"status"`
	NextAction   string      `json:"nextAction"`
	History      *History    `json:"history,omitempty"`
	ForgeRetired bool        `json:"forgeRetired"`
	Observation  Observation `json:"observation"`
	Renewals     []Check     `json:"renewals"`
	Recovery     []Recovery  `json:"recovery"`

	Decision string  `json:"decision"`
	Blockers int     `json:"blockers"`
	Groups   []Group `json:"groups"`
}

func (g *Group) add(key, label string, ok bool, detail string) {
	g.Checks = append(g.Checks, Check{Key: key, Label: label, Passed: ok, Detail: detail})
}
func (g *Group) witness(key, label string, records []models.HandoverCheck, now time.Time) {
	g.review(key, label, g.Scope, records, now)
}
func (g *Group) review(key, label, expected string, records []models.HandoverCheck, now time.Time) {
	c := Check{Key: key, Label: label, Manual: true, Detail: "Evidence required", EvidenceScope: expected}
	for _, e := range records {
		if e.ProjectID != g.ID || e.Criterion != key {
			continue
		}
		if e.Reference != "" {
			c.Detail = e.Reference + " · " + e.CreatedAt.Format("2006-01-02")
			c.Passed = (e.Scope == expected || e.Scope == g.Scope) && !e.CreatedAt.After(now) && now.Sub(e.CreatedAt) < 90*24*time.Hour
			if !c.Passed {
				if e.Scope != expected && e.Scope != g.Scope {
					c.Detail = "Settings changed since verification · " + c.Detail
				} else {
					c.Detail = "Evidence expired or date unavailable · " + c.Detail
				}
			}
		}
		break
	}
	if !c.Passed {
		for _, suffix := range []string{" verified", " tested", " reviewed"} {
			c.Label = strings.TrimSuffix(c.Label, suffix)
		}
	}
	g.Checks = append(g.Checks, c)
}
func scope(v ...any) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintln(v...)))) }
func Build(ctx context.Context, s models.Server) (Report, error) {
	var out Report
	now := date.Now(ctx)
	projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).OrderBy("name").Get(ctx)
	if err != nil {
		return out, err
	}
	rows, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).Get(ctx)
	if err != nil {
		return out, err
	}
	records, err := model.Query[models.HandoverCheck]().WhereEq("server_id", s.ID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return out, err
	}
	out.evidence(s, records, now)
	inv := map[string][]models.Resource{}
	for _, o := range rows {
		if o.CheckedAt != nil && o.Issue == "" && !o.CheckedAt.After(now) && now.Sub(*o.CheckedAt) <= 15*time.Minute {
			inv[o.Kind] = o.Items.V
		}
	}
	reviews, err := model.Query[models.ProjectReview]().WhereEq("server_id", s.ID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return out, err
	}
	latest := map[int64]map[string]models.ProjectReview{}
	for _, v := range reviews {
		if latest[v.ProjectID] == nil {
			latest[v.ProjectID] = map[string]models.ProjectReview{}
		}
		if latest[v.ProjectID][v.Area].ID == 0 {
			latest[v.ProjectID][v.Area] = v
		}
	}
	server := Group{Name: s.Name, Scope: scope(s.ID, s.Host, s.Port, s.RemoteUser, s.KeyPath)}
	complete := true
	for _, k := range []string{"projects", "nginx", "certificates", "publicHTTP", "monitoring", "diagnostics", "systemCron", "systemd", "supervisor"} {
		if len(inv[k]) == 0 {
			complete = false
		}
	}
	server.add("inventory", "Fresh inventory", complete, "Scan within 15 minutes. Resolve missing or failed collectors.")
	coveredSites, retained := applicationCoverage(projects, inv["projects"])
	server.add("coverage", "All detected applications adopted", coveredSites, fmt.Sprintf("%d adopted · %d detected · %d retained checkouts", len(projects), len(inv["projects"]), retained))
	jobs := 0
	for _, v := range inv["systemCron"] {
		if v["task"] == "Certificate renewal" {
			jobs++
		}
	}
	server.add("schedules", "Legacy renewal jobs retired", jobs == 0 && len(inv["systemCron"]) > 0, fmt.Sprintf("%d legacy schedules", jobs))
	for _, pair := range [][2]string{{"console", "Provider recovery session tested"}, {"ssh", "SSH ownership and interactive administration verified"}, {"dependencies", "Scheduled tasks, database permissions and external dependencies reviewed"}, {"queues", "Worker processing and scheduled work verified"}, {"terms", "Account terms, billing and disconnection effects reviewed"}} {
		if pair[0] == "terms" && out.ForgeRetired {
			continue
		}
		server.witness(pair[0], pair[1], records, now)
	}
	monitor := models.Resource{}
	for _, v := range inv["monitoring"] {
		if v["name"] == "Monitor" {
			monitor = v
		}
	}

	stamp, _ := strconv.ParseInt(monitor["checked"], 10, 64)
	elapsed := now.Sub(time.Unix(stamp, 0))
	supervised := len(inv["supervisor"]) > 0
	for _, worker := range inv["supervisor"] {
		supervised = supervised && worker["state"] == "RUNNING" && slices.Contains(strings.Fields(monitor["workerNames"]), worker["name"])
	}
	schedules := 0
	for _, item := range inv["systemCron"] {
		if item["task"] == "Laravel scheduler" {
			schedules++
			root := strings.TrimSuffix(item["directory"], "/")
			supervised = supervised && slices.Contains(strings.Fields(monitor["schedulerNames"]), root[strings.LastIndex(root, "/")+1:])
		}
	}
	for _, unit := range []string{"nginx.service", "mysql.service", "redis-server.service", "cron.service", "supervisor.service", "certbot.timer"} {
		supervised = supervised && slices.Contains(strings.Fields(monitor["serviceNames"]), unit)
	}
	for _, project := range projects {
		if project.Kind == "Laravel PHP" {
			unit := "php" + project.Settings.V["php"] + "-fpm.service"
			supervised = supervised && slices.Contains(strings.Fields(monitor["serviceNames"]), unit)
		}
	}
	fresh := monitor["mode"] == "local" && monitor["timerCovered"] == "yes" && elapsed >= 0 && elapsed <= 15*time.Minute
	server.add("monitoring", "Live monitoring, workers and scheduled services", supervised && schedules > 0 && fresh && operational(monitor, inv["monitoring"]), "Open Monitoring and resolve incidents. Confirm local samples are less than 15 minutes old.")
	for _, name := range strings.Fields(monitor["renewalHosts"]) {
		matched := false
		for _, cert := range inv["certificates"] {
			if slices.Contains(strings.Fields(cert["domains"]), name) {
				for _, p := range projects {
					if slices.Contains(strings.Fields(cert["domains"]), p.Domain) {
						matched = true
					}
				}
			}
		}
		if !matched {
			server.add("alias-"+name, "Review certificate coverage for "+name, false, "Link the hostname to a managed website or correct the monitor configuration.")
		}
	}
	out.continuity(&server, monitor, records, now, supervised && schedules > 0 && fresh)
	out.renewals(managedCertificates(inv["certificates"], projects, monitor), now)
	files, backupErr := services.LocalBackups(s.ID)
	out.Groups = append(out.Groups, server)
	seen := map[string]bool{}
	for _, p := range projects {
		b := recovery(p, files, backupErr == nil, now)
		live := models.Resource{}
		for _, v := range inv["projects"] {
			if v["root"] == p.Root {
				live = v
			}
		}
		ds, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(1).Get(ctx)
		if err != nil {
			return out, err
		}
		var d models.Deployment
		if len(ds) > 0 {
			d = ds[0]
		}
		b.PreviousRecorded = d.Status == "success" && d.Previous != ""
		if d.Status == "failed" || d.Status == "unknown" {
			out.Insights.Attention = append(out.Insights.Attention, Finding{p.Domain, "Last deployment " + d.Status + ". Check the live revision before retrying.", "Review deployment", fmt.Sprintf("/operations/%d", d.OperationID)})
		}

		g := Group{Name: p.Name, ID: p.ID, Scope: scope(server.Scope, p.ID, p.Domain, p.Repo, p.Branch, p.Root, live["revision"], live["current"], p.Settings.V["trigger"], p.Settings.V["workflow"])}
		if key := p.Settings.V["deployKey"]; key != "" {
			g.Scope = scope(g.Scope, key)
		}
		if p.Settings.V["interactive"] == "postgres" && d.ID == 0 && live["revision"] != "" && live["owner"] == p.Owner && !seen[p.Root] {
			g.Scope = scope(g.Scope, live["revision"])
			g.witness("release", "Compare the live release "+live["revision"]+" with the published commit", records, now)
		} else {
			g.add("release", "Live Harbor revision", !seen[p.Root] && d.Status == "success" && d.Revision != "" && (d.Revision == live["revision"] || p.Settings.V["interactive"] == "postgres" && len(live["revision"]) == 12 && strings.HasPrefix(d.Revision, live["revision"])) && d.Candidate != "" && d.Candidate == live["current"] && p.Owner == live["owner"] && !strings.HasPrefix(p.Settings.V["workflow"], "blocked-"), live["revision"])
		}
		seen[p.Root] = true
		if p.Settings.V["interactive"] == "postgres" && p.Kind == "Laravel Go" {
			names := strings.Fields(monitor["serviceNames"])
			prefix := "harbor-" + p.Owner + "-"
			var missing []string
			for _, suffix := range []string{"web.service", "worker-0.service", "schedule.timer"} {
				if !slices.Contains(names, prefix+suffix) {
					missing = append(missing, prefix+suffix)
				}
			}
			message := "Web, worker and scheduler timer included in monitoring."
			if len(missing) > 0 {
				message = "Review service coverage in Monitoring. Missing " + strings.Join(missing, ", ")
			}
			g.add("serviceCoverage", "Application service monitoring", fresh && len(missing) == 0, message)
		}
		if p.Settings.V["trigger"] == "" && p.Settings.V["interactive"] == "postgres" {
			g.review("independent", "Confirm this site has no external deployment trigger", scope(models.RepositoryScope(s, p), p.Settings.V["trigger"], p.Settings.V["workflow"]), records, now)
		} else {
			g.add("trigger", "No competing deployments", slices.Contains([]string{"paused", "none"}, p.Settings.V["trigger"]), "Disable external deployment triggers and update website settings.")
		}
		route := false
		for _, v := range inv["publicHTTP"] {
			if v["name"] == p.Domain && v["state"] == "Healthy" && v["scheme"] == "https" {
				route = true
			}
		}
		g.add("route", "Public HTTPS route", route && slices.Contains(strings.Fields(live["domains"]), p.Domain) && !strings.HasSuffix(p.Domain, ".on-forge.com"), p.Domain)
		cert := models.Resource{}
		for _, v := range inv["certificates"] {
			if slices.Contains(strings.Fields(v["domains"]), p.Domain) {
				cert = v
				break
			}
		}
		active := cert["timer"] == "Enabled" && cert["renewalFailure"] == "" && cert["review"] == "" && cert["renewal"] == "Certbot deploy hook" && slices.Contains(strings.Split(cert["localTLS"], " · "), p.Domain+" Verified")
		for _, name := range strings.Fields(cert["domains"]) {
			active = active && slices.Contains(strings.Split(cert["localTLS"], " · "), name+" Verified")
		}
		g.add("tls", "Independent certificate and active timer", active, cert["localTLS"]+" "+cert["renewalFailure"])
		g.add("rehearsal", "Independent renewal tested", active && rehearsed(cert, now), "Run a staging renewal in Certificates and verify all names.")
		detail := cert["domains"]
		for _, host := range strings.Fields(cert["domains"]) {
			if !slices.Contains(strings.Fields(monitor["renewalHosts"]), host) {
				detail = "Missing renewal monitoring for " + host + ". Review certificate coverage before updating Monitoring."
				break
			}
		}
		g.add("monitor", "Monitor covers route and all certificate names", active && covered(monitor, p.Domain, cert["domains"]), detail)
		if p.Kind == "Laravel PHP" {
			dbReview := latest[p.ID]["database"]
			policy := latest[p.ID]["schedule"]
			expected := models.ReviewScope(s, p)
			valid := dbReview.State == "verified" && dbReview.Scope == expected && dbReview.Generation != "" && dbReview.Generation == live["databaseGeneration"] && live["current"] == p.Settings.V["current"] && !dbReview.CreatedAt.After(now) && now.Sub(dbReview.CreatedAt) < 90*24*time.Hour
			detail := "Open Databases to prepare separate runtime and migration logins"
			if dbReview.ID != 0 {
				detail = fmt.Sprintf("%s · %s (data) · %s (schema changes) · %s", dbReview.DatabaseName, dbReview.Runtime, dbReview.Migration, dbReview.State)
				if dbReview.State == "layout_review" && dbReview.Scope == expected {
					detail = services.ErrDatabaseLayout.Error()
				} else if !valid {
					detail += " · Verify both releases and refresh inventory"
				}
				g.Scope = scope(g.Scope, dbReview.ID, live["databaseGeneration"])
			}
			g.add("database", "Scoped runtime and migration accounts", valid, detail)
			active := false
			for _, job := range inv["systemCron"] {
				dir := strings.TrimSuffix(job["directory"], "/")
				if job["task"] == "Laravel scheduler" && (dir == p.Root || dir == p.Root+"/current") {
					active = true
				}
			}
			if policy.ID != 0 {
				label := map[string]string{"active": "Expected active", "inactive": "Intentionally inactive", "review": "Review required"}[policy.State]
				releases := ds
				if !models.ScheduleMatches(s, p, policy, ds) {
					releases, err = model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(10).Get(ctx)
					if err != nil {
						return out, err
					}
				}
				match := models.ScheduleMatches(s, p, policy, releases) && len(inv["systemCron"]) > 0 && ((policy.State == "active" && active) || (policy.State == "inactive" && !active))
				if !match {
					label += " · Compare the declared policy with current cron entries"
				}
				g.add("schedulePolicy", "Scheduler policy", match, label)
			} else {
				g.add("schedulePolicy", "Scheduler policy", false, "Review whether this site should run scheduled tasks.")
			}
		}
		repo := models.RepositoryScope(s, p)
		published := publishedRevision(p.ID, repo, records, now)
		if published != "" {
			g.add("git", "Independent repository access verified", true, p.Branch+" · "+published)
		} else {
			g.review("git", "Independent repository access verified", repo, records, now)
		}
		identity := scope(server.Scope, p.ID, p.Root, p.Domain, p.Owner)
		if releaseSharesData(p, d, live, inv["projects"]) {
			g.add("recovery", "Previous release and shared files available", true, "The recorded rollback target shares storage and environment with the current release. Check database compatibility before rollback.")
		} else {
			g.review("recovery", "Rollback and shared files verified", scope(identity, live["current"], d.Previous, live["storage"], live["environment"]), records, now)
			c := &g.Checks[len(g.Checks)-1]
			if !c.Passed {
				switch {
				case d.Previous == "":
					c.Detail = "No recorded rollback target. Retain the current release during the next successful deployment."
				case strings.HasPrefix(path.Base(live["storage"]), "storage-hbnew"):
					c.Detail = "The previous release uses separate data. Verify how newer writes will be preserved before rollback."
				default:
					c.Detail = "Previous release recorded. Verify shared storage and environment before rollback."
				}
			}
		}
		g.review("resources", "Application data, workers and schedules verified", scope(identity, live["databaseGeneration"], latest[p.ID]["schedule"].State, p.Settings.V["workflow"], live["revision"]), records, now)
		if staticOnly(p, live, inv) {
			live["staticOnly"] = "yes"
		}
		g.resources(p, live, monitor, inv, latest[p.ID]["schedule"], out.Observation.Active)
		b.components(p, identity, published, live, records, now)
		if noManagedWorker(p, inv) && live["owner"] == p.Owner {
			live["workerInventory"] = "none"
		}
		b.siteFiles(s, p, live, files, now)
		if p.Kind == "Laravel PHP" && latest[p.ID]["schedule"].State == "inactive" && slices.ContainsFunc(g.Checks, func(c Check) bool { return c.Key == "schedulePolicy" && c.Passed }) {
			for i := range b.Components {
				c := &b.Components[i]
				if c.Key == "schedulerRestore" {
					c.Manual = false
					c.Status = "not_applicable"
					c.Passed = true
					c.Detail = "Scheduler intentionally inactive. The current schedule matches this policy."
				}
			}
		}
		out.Recovery = append(out.Recovery, b)
		out.Groups = append(out.Groups, g)
	}
	for _, g := range out.Groups {
		for _, c := range g.Checks {
			if !c.Passed {
				out.Blockers++
			}
		}
	}
	out.summarize(complete, monitor)
	out.analyze(s, rows, inv, monitor, now)
	for _, item := range inv["monitoring"] {
		if item["severity"] == "critical" {
			out.Status = "critical"
			out.NextAction = "Open Monitoring to investigate the failed check."
		}
	}
	out.Decision = "NO-GO"
	if out.Blockers == 0 {
		out.Decision = "GO"
	}
	return out, nil
}
func covered(m models.Resource, domain, names string) bool {
	if m["timerCovered"] != "yes" || !slices.Contains(strings.Fields(m["routeHosts"]), domain) {
		return false
	}
	for _, n := range strings.Fields(names) {
		if !slices.Contains(strings.Fields(m["renewalHosts"]), n) || !slices.Contains(strings.Fields(m["routeHosts"]), n) {
			return false
		}
	}
	return names != ""
}
func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	report, err := Build(r, s)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(report).WithHeader("Cache-Control", "no-store")
}
func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	f, err := r.Bind[struct {
		ProjectID          int64  `json:"projectId"`
		Key                string `json:"key"`
		Scope              string `json:"scope"`
		Reference          string `json:"reference"`
		Evidence           string `json:"evidence"`
		Start              int64  `json:"start"`
		End                int64  `json:"end"`
		PersonallyVerified bool   `json:"personallyVerified"`
		ConfirmOffline     bool   `json:"confirmOffline"`
		Revoke             bool   `json:"revoke"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if f.Revoke {
		f.Reference = ""
	} else if f.Reference == "" && f.Key != "offline_hour" && f.Key != "observation" && f.PersonallyVerified {
		f.Reference = "Confirmed by owner on this Mac"
	} else if f.Key != "offline_hour" && f.Key != "observation" && !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._()-]{2,79}$`).MatchString(f.Reference) {
		return web.Invalid("reference", "Enter a private record label without credentials.")
	}
	report, err := Build(r, s)
	if err != nil {
		return web.Fail(err)
	}
	for _, b := range report.Recovery {
		report.Groups = append(report.Groups, Group{ID: b.ProjectID, Checks: b.Components})
	}
	for _, g := range report.Groups {
		if g.ID != f.ProjectID {
			continue
		}
		for _, c := range g.Checks {
			expected := g.Scope
			if c.EvidenceScope != "" {
				expected = c.EvidenceScope
			}
			if c.Manual && c.Key == f.Key && expected == f.Scope {
				if c.Key == "offline_hour" && !f.Revoke {
					o := report.Observation
					if !f.ConfirmOffline || !slices.Contains(o.Windows, Interval{f.Start, f.End}) {
						return web.Invalid("reference", "Confirm the exact interval with Harbor closed.")
					}
					f.Reference = offlineReference(f.Start, f.End)
				}
				if c.Key == "observation" && !f.Revoke {
					f.Reference = reviewedSamples(f.Evidence, g.Scope, expected, date.Now(r))
					if f.Reference == "" || report.Observation.HealthyHours < 168 {
						return web.Invalid("reference", "Review the seven-day report for this monitoring configuration.")
					}
				}
				e := models.HandoverCheck{ServerID: s.ID, ProjectID: g.ID, Scope: expected, Criterion: c.Key, Reference: f.Reference}
				if err := model.Create(r, &e); err != nil {
					return web.Fail(err)
				}
				return web.JSON(e).WithHeader("Cache-Control", "no-store")
			}
		}
	}
	return web.Invalid("key", "Refresh the checklist. Only manual checks can be recorded.")
}

// Observation and renewal run in parallel. The offline check can only be signed after the interval.
func BeforeObservation(report Report) error {
	if report.ForgeRetired {
		return nil
	}
	for _, g := range report.Groups {
		for _, c := range g.Checks {
			if !c.Passed && !slices.Contains([]string{"rotation", "observation", "offline", "offline_hour", "terms"}, c.Key) {
				return fmt.Errorf("complete %s · %s before starting observation", g.Name, c.Label)
			}
		}
	}
	if len(report.Groups) < 2 {
		return fmt.Errorf("missing project coverage")
	}
	return nil
}

func releaseSharesData(p models.Project, d models.Deployment, live models.Resource, inventory []models.Resource) bool {
	if d.Status != "success" || d.Candidate != live["current"] || live["owner"] != p.Owner || path.Dir(d.Previous) != p.Root+"/releases" || path.Clean(d.Previous) != d.Previous || d.Previous == d.Candidate {
		return false
	}
	target := path.Base(d.Previous)
	if slices.Contains(strings.Fields(live["sharedReleases"]), target) {
		return true
	}
	legacy := p.Settings.V["legacyRoot"]
	if legacy == "" || !slices.Contains(strings.Fields(live["retainedReleases"]), target) {
		return false
	}
	var rows []models.Resource
	for _, row := range inventory {
		if row["root"] == legacy || row["root"] == p.Root {
			rows = append(rows, row)
		}
	}
	covered, retained := applicationCoverage([]models.Project{p}, rows)
	return covered && retained == 1
}

func applicationCoverage(projects []models.Project, rows []models.Resource) (bool, int) {
	remaining := map[string]models.Resource{}
	for _, row := range rows {
		remaining[row["root"]] = row
	}
	if len(remaining) != len(rows) || len(projects) == 0 {
		return false, 0
	}
	retained := 0
	for _, p := range projects {
		live, ok := remaining[p.Root]
		if !ok {
			return false, retained
		}
		delete(remaining, p.Root)
		root := p.Settings.V["legacyRoot"]
		if root == "" {
			continue
		}
		old, ok := remaining[root]
		if !ok || old["sites"] != "" || old["domains"] != "" || old["owner"] != p.Owner || old["current"] != root ||
			old["revision"] == "" || old["revision"] != p.Settings.V["legacyRevision"] || live["sites"] != p.Domain ||
			live["environment"] != root+"/.env" || live["storage"] != root+"/storage" {
			return false, retained
		}
		delete(remaining, root)
		retained++
	}
	return len(remaining) == 0, retained
}

func servedRotation(name string, certificates []models.Resource, now time.Time) bool {
	valid := false
	for _, c := range certificates {
		if !slices.Contains(strings.Fields(c["domains"]), name) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, c["lastRenewal"])
		fingerprint := regexp.MustCompile("^[a-f0-9]{64}$")
		if valid || err != nil || at.After(now) || !fingerprint.MatchString(c["fingerprint"]) || !fingerprint.MatchString(c["previousFingerprint"]) || c["fingerprint"] == c["previousFingerprint"] || c["renewal"] != "Certbot deploy hook" || c["timer"] != "Enabled" || c["renewalFailure"] != "" || c["review"] != "" || !slices.Contains(strings.Split(c["localTLS"], " · "), name+" Verified") {
			return false
		}
		valid = true
	}
	return valid
}

func rehearsed(cert models.Resource, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, cert["simulation"])
	if err != nil || at.After(now) || now.Sub(at) > 90*24*time.Hour || cert["timer"] != "Enabled" || cert["renewal"] != "Certbot deploy hook" || cert["review"] != "" || cert["renewalFailure"] != "" || cert["fingerprint"] == "" {
		return false
	}
	for _, name := range strings.Fields(cert["domains"]) {
		if !slices.Contains(strings.Split(cert["localTLS"], " · "), name+" Verified") {
			return false
		}
	}
	return cert["domains"] != ""
}

func operational(m models.Resource, rows []models.Resource) bool {
	if m["state"] == "Healthy" {
		return true
	}
	if m["state"] != "Degraded" {
		return false
	}
	warnings := 0
	for _, row := range rows {
		if strings.HasPrefix(row["name"], "Incident ") {
			if !regexp.MustCompile(`^Disk warning \([0-9]{1,2}%\)$`).MatchString(row["detail"]) {
				return false
			}
			warnings++
		}
	}
	return warnings == 1
}
