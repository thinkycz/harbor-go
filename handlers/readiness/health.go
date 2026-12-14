package readiness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services"
	"go.laravel.com/model"
)

const retired = "forge-retired"

type History struct {
	Provider       string    `json:"provider"`
	RecordedAt     time.Time `json:"recordedAt"`
	OwnerConfirmed bool      `json:"ownerConfirmed"`
}

func RecordRetirement(ctx context.Context, s models.Server) error {
	records, err := model.Query[models.HandoverCheck]().WhereEq("server_id", s.ID).WhereEq("criterion", retired).Get(ctx)
	if err != nil || len(records) > 0 {
		return err
	}
	return model.Create(ctx, &models.HandoverCheck{ServerID: s.ID, Criterion: retired, Scope: scope(s.ID, s.Host, s.Port), Reference: "Owner confirmed Forge retirement and subscription cancellation"})
}

type Interval struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}
type Observation struct {
	Windows         []Interval `json:"windows,omitempty"`
	Active          bool       `json:"active"`
	Since           int64      `json:"since,omitempty"`
	Checked         int64      `json:"checked"`
	HealthyHours    int        `json:"healthyHours"`
	RequiredHours   int        `json:"requiredHours"`
	Verified        bool       `json:"verified"`
	OfflineVerified bool       `json:"offlineVerified"`
	OfflineStart    int64      `json:"offlineStart,omitempty"`
	OfflineEnd      int64      `json:"offlineEnd,omitempty"`
	Routes          int        `json:"routes"`
	Alerts          int        `json:"alerts"`
}
type Recovery struct {
	Failed           bool `json:"failed,omitempty"`
	staticTree       string
	Components       []Check    `json:"components"`
	RestoreMS        int64      `json:"restoreMs,omitempty"`
	PreviousRecorded bool       `json:"previousRecorded"`
	ProjectID        int64      `json:"projectId"`
	Domain           string     `json:"domain"`
	Latest           *time.Time `json:"latest,omitempty"`
	Verified         string     `json:"verified,omitempty"`
	Scope            string     `json:"scope"`
	Key              bool       `json:"keyAvailable"`
	Readable         bool       `json:"readable"`
}

func recovery(p models.Project, files []services.LocalBackup, readable bool, now time.Time) Recovery {
	r := Recovery{ProjectID: p.ID, Domain: p.Domain, Scope: "Unknown", Readable: readable}
	for _, f := range files {
		if f.SiteFiles || services.SnapshotProject(f) != p.ID || f.Created.After(now) || r.Latest != nil && !f.Created.After(*r.Latest) {
			continue
		}
		r.Latest = &f.Created
		r.Key = f.Key
		r.Scope = "Database"
		if strings.HasSuffix(f.File, ".tar.gz.age") {
			r.Scope = "Release files"
		}
		r.Failed = f.Failed
		r.staticTree = f.StaticTree
		r.Verified = ""
		r.RestoreMS = 0
		if t, e := time.Parse(time.RFC3339, f.Verified); !f.Failed && e == nil && !t.After(now) && t.Unix() >= f.Created.Unix() && f.Project == p.ID {
			r.Verified = f.Verified
			r.RestoreMS = f.RestoreMS
		}
	}
	return r
}

func (r *Report) evidence(s models.Server, records []models.HandoverCheck, now time.Time) {
	for _, e := range records {
		if e.Criterion == retired && e.ProjectID == 0 && e.ServerID == s.ID && e.Scope == scope(s.ID, s.Host, s.Port) && e.Reference != "" && !e.CreatedAt.After(now) {
			r.ForgeRetired = true
			r.History = &History{"Forge", e.CreatedAt, true}
			return
		}
	}
}

// Use only the contiguous tail of successful host samples for an offline review.
// Compare these windows with clean desktop exits and subsequent launches.
func offlineWindows(m models.Resource, checked int64) []Interval {
	var rows [][]float64
	since, _ := strconv.ParseInt(m["healthySince"], 10, 64)
	if since <= 0 || json.Unmarshal([]byte(m["history"]), &rows) != nil || len(rows) == 0 {
		return nil
	}
	if len(rows) > 288 {
		rows = rows[len(rows)-288:]
	}
	var windows []Interval
	prev := checked
	end := len(rows) - 1
	for i := end; i >= 0; i-- {
		row := rows[i]
		if len(row) < 4 || row[3] != 0 || row[0] != float64(int64(row[0])) {
			break
		}
		at := int64(row[0])
		if at < since || i == len(rows)-1 && at != checked || i < len(rows)-1 && (at >= prev || prev-at > 900) {
			break
		}
		for end > i && int64(rows[end][0])-at >= 3600 {
			windows = append(windows, Interval{at, int64(rows[end][0])})
			end--
		}
		prev = at
	}
	return windows
}

func (r *Report) continuity(g *Group, m models.Resource, records []models.HandoverCheck, now time.Time, ok bool) {
	o := &r.Observation
	o.RequiredHours = 168
	o.Checked, _ = strconv.ParseInt(m["checked"], 10, 64)
	o.Routes, _ = strconv.Atoi(m["routes"])
	o.Alerts, _ = strconv.Atoi(m["alerts"])
	since, _ := strconv.ParseInt(m["healthySince"], 10, 64)
	active := ok && m["state"] == "Healthy" && m["observing"] == "yes" && since > 0 && since <= o.Checked && o.Routes > 0 && o.Alerts == 0
	o.Active = active
	if active {
		o.Since = since
		o.HealthyHours = int((o.Checked - since) / 3600)
		o.Windows = offlineWindows(m, o.Checked)
		if len(o.Windows) > 0 {
			o.OfflineStart, o.OfflineEnd = o.Windows[0].Start, o.Windows[0].End
		}
	}
	expected := observationScope(g.Scope, m)
	for _, key := range []string{"observation", "offline_hour"} {
		c := Check{Key: key, Manual: true, EvidenceScope: expected, Label: "Seven days of continuous monitoring", Detail: "Collecting server samples. A scope change, incident or gap over 15 minutes resets continuity."}
		if key == "offline_hour" {
			c.Label = "Harbor closed for one hour"
			c.Detail = "Harbor automatically matches a clean quit and reopening with an hour of successful server samples."
		}
		for _, e := range records {
			if e.ProjectID != 0 || e.Criterion != key {
				continue
			}
			if active && e.Scope == expected && e.Reference != "" && !e.CreatedAt.After(now) && now.Sub(e.CreatedAt) < 90*24*time.Hour {
				c.Passed = true
				c.Detail = "Evidence reviewed " + e.CreatedAt.Format("2006-01-02")
				if key == "offline_hour" {
					c.Detail += " · " + e.Reference
				}
			}
			break
		}
		if key == "observation" {
			c.Passed = o.HealthyHours >= 168 && active
			if c.Passed {
				c.Manual = false
				c.Detail = "Seven days verified by the continuous, configuration-bound server monitor."
			}
			o.Verified = c.Passed
		} else {
			if active && !c.Passed {
				if w, ok := closedWindow(m, now); ok {
					c.Passed = true
					c.Manual = false
					c.Detail = "Harbor was closed during successful server samples · " + offlineReference(w.Start, w.End)
				}
			}
			o.OfflineVerified = c.Passed
		}
		g.Checks = append(g.Checks, c)
	}
}

// Inventory also includes dormant server defaults. Keep the complete lineage
// whenever any name belongs to an adopted site or a monitored hostname.
func managedCertificates(certs []models.Resource, projects []models.Project, monitor models.Resource) []models.Resource {
	hosts := strings.Fields(monitor["routeHosts"] + " " + monitor["renewalHosts"])
	for _, p := range projects {
		hosts = append(hosts, p.Domain)
	}
	var managed []models.Resource
	for _, c := range certs {
		for _, host := range strings.Fields(c["domains"]) {
			if slices.Contains(hosts, host) {
				managed = append(managed, c)
				break
			}
		}
	}
	return managed
}

func (r *Report) renewals(certs []models.Resource, now time.Time) {
	for _, c := range certs {
		names := strings.Fields(c["domains"])
		if len(names) == 0 {
			continue
		}
		passed := true
		for _, n := range names {
			passed = passed && servedRotation(n, certs, now)
		}
		item := Check{Key: "rotation", Label: strings.Join(names, ", "), Passed: passed, Detail: "Waiting for a scheduled renewal and verified reload on every name.", Status: "collecting_evidence"}
		if passed {
			item.Status = "healthy"
			item.Detail = "Scheduled renewal verified " + c["lastRenewal"]
		}
		if c["renewalFailure"] != "" || c["timer"] != "Enabled" || c["review"] != "" {
			item.Passed = false
			item.Status = "review"
			item.Detail = "Review the timer and certificate in Certificates. " + c["renewalFailure"]
		}
		if days, err := strconv.Atoi(c["days"]); err == nil && days < 0 {
			item.Status = "critical"
			item.Detail = "Certificate expired. Review Certificates now."
			item.Passed = false
		}
		r.Renewals = append(r.Renewals, item)
	}
}

func (r *Report) summarize(fresh bool, monitor models.Resource) {
	r.Status = "healthy"
	rank := []string{"healthy", "collecting_evidence", "review", "unknown", "warning", "critical"}
	raise := func(status string) {
		if slices.Index(rank, status) > slices.Index(rank, r.Status) {
			r.Status = status
		}
	}
	if !fresh || len(r.Renewals) == 0 || len(r.Recovery) == 0 {
		raise("unknown")
	}
	for _, c := range r.Renewals {
		raise(c.Status)
	}
	for _, b := range r.Recovery {
		if !b.Readable {
			raise("unknown")
		} else if !b.Key || b.Verified == "" {
			raise("review")
		}
	}
	for i := range r.Groups {
		for j := range r.Groups[i].Checks {
			c := &r.Groups[i].Checks[j]
			c.Status = "healthy"
			if !c.Passed {
				c.Status = "review"
				switch {
				case c.Key == "monitoring" && monitor["state"] == "Degraded":
					c.Status = "warning"
					c.Detail = "Open Monitoring for incident details."
				case !fresh && !c.Manual, c.Key == "inventory":
					c.Status = "unknown"
					c.Detail = "Refresh inventory to check this item."
				case (c.Key == "observation" || c.Key == "offline_hour") && !r.Observation.Active:
					c.Status = "unknown"
					c.Detail = "Refresh inventory and check server monitoring."
				case c.Key == "observation" || c.Key == "offline_hour":
					c.Status = "collecting_evidence"

				case c.Key == "monitoring" && (monitor["state"] == "" || monitor["state"] == "Stale"):
					c.Status = "unknown"
				}
				raise(c.Status)
			}
		}
	}
	if r.Observation.Alerts > 0 {
		raise("warning")
	}
	r.NextAction = map[string]string{"healthy": "Keep monitoring enabled.", "unknown": "Refresh inventory and check local backup access.", "review": "Review the listed website checks and recovery coverage.", "collecting_evidence": "Check observation progress and wait for scheduled renewals.", "warning": "Open Monitoring to investigate current incidents.", "critical": "Review the affected certificate or service immediately."}[r.Status]
}

func offlineReference(start, end int64) string {
	return fmt.Sprintf("%s – %s UTC", time.Unix(start, 0).UTC().Format("2006-01-02 15:04"), time.Unix(end, 0).UTC().Format("2006-01-02 15:04"))
}

func closedWindow(m models.Resource, now time.Time) (Interval, bool) {
	dir := os.Getenv("HARBOR_DATA_DIR")
	if dir == "" {
		return Interval{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, "desktop-intervals.json"))
	var intervals [][]int64
	var rows [][]float64
	since, _ := strconv.ParseInt(m["healthySince"], 10, 64)
	checked, _ := strconv.ParseInt(m["checked"], 10, 64)
	if err != nil || len(raw) > 16384 || since <= 0 || checked > now.Unix() || json.Unmarshal(raw, &intervals) != nil || json.Unmarshal([]byte(m["history"]), &rows) != nil {
		return Interval{}, false
	}
	for _, span := range intervals {
		if len(span) != 2 || span[1] > now.Unix() || span[0] <= 0 || span[1]-span[0] < 3600 {
			continue
		}
		var start, last int64
		for _, row := range rows {
			if len(row) < 4 || row[3] != 0 || float64(int64(row[0])) != row[0] {
				start = 0
				last = 0
				continue
			}
			at := int64(row[0])
			if at <= span[0] || at >= span[1] || at < since || at > checked {
				continue
			}
			if start == 0 || at <= last || at-last > 900 {
				start = at
			}
			last = at
			if last-start >= 3600 {
				return Interval{start, last}, true
			}
		}
	}
	return Interval{}, false
}
