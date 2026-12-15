package readiness

import (
	"app/models"
	"app/services"
	"regexp"
	"strings"
	"time"
)

func publishedRevision(id int64, repo string, records []models.HandoverCheck, now time.Time) string {
	for _, e := range records {
		if e.ProjectID != id || e.Criterion != "published" {
			continue
		}
		if e.Scope == repo && !e.CreatedAt.After(now) && now.Sub(e.CreatedAt) < 90*24*time.Hour && regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$").MatchString(e.Reference) {
			return e.Reference
		}
		break
	}
	return ""
}

func (b *Recovery) components(p models.Project, identity, published string, live models.Resource, records []models.HandoverCheck, now time.Time) {
	g := Group{ID: p.ID, Scope: scope(identity, "rebuild")}
	revision := live["revision"]
	matches := published != "" && (published == revision || p.Kind == "Laravel Go" && len(revision) == 12 && strings.HasPrefix(published, revision))
	detail := "Compare the published branch with the live revision before rebuilding."
	if matches {
		detail = "Published revision " + published
	}
	g.add("repository", "Git repository", matches, detail)
	db := b.Readable && b.Key && b.Verified != "" && b.Scope == "Database"
	detail = "Restore an encrypted database copy on this Mac and verify its integrity."
	if db {
		detail = "Database restored in isolation on " + b.Verified
	} else if b.Scope == "Release files" {
		detail = "The latest archive contains release files. Check whether this site also needs a database."
	}
	g.add("databaseRestore", "Database", db, detail)
	g.review("environmentRestore", "Environment configuration", scope(identity, live["environment"], live["databaseGeneration"]), records, now)
	g.review("uploadsRestore", "Uploaded files", scope(identity, live["storage"]), records, now)
	g.review("secretRestore", "Application secrets", scope(identity, live["environment"], live["databaseGeneration"], "secrets"), records, now)
	g.review("schedulerRestore", "Scheduled tasks", scope(identity, p.Settings.V["workflow"], revision, "schedule"), records, now)
	g.review("workerRestore", "Workers", scope(identity, p.Settings.V["workflow"], revision, "workers"), records, now)
	g.review("siteRestore", "Full website rebuilt in isolation", scope(identity, revision, live["storage"], live["environment"], live["databaseGeneration"], p.Settings.V["workflow"], published), records, now)
	for i := range g.Checks {
		c := &g.Checks[i]
		c.Status = "review"
		if c.Passed {
			c.Status = "healthy"
		} else if c.Manual && c.Detail == "Evidence required" {
			c.Detail = "Record a private reference after an isolated test. Document any component the site does not use."
		}
		if c.Manual && live["current"] == "" {
			c.Passed = false
			c.Manual = false
			c.Status = "unknown"
			c.Detail = "Refresh website inventory first."
		}
	}
	b.Components = g.Checks
	if p.Kind == "Static site" && live["staticOnly"] == "yes" && live["staticTree"] != "" && b.Scope == "Release files" {
		for i := range b.Components {
			c := &b.Components[i]
			switch c.Key {
			case "databaseRestore", "environmentRestore", "secretRestore", "uploadsRestore", "schedulerRestore", "workerRestore":
				c.Passed = true
				c.Manual = false
				c.Status = "not_applicable"
				c.Detail = "Self-contained static release. No local application runtime, data directory or associated jobs detected."
			case "siteRestore":
				if b.Readable && b.Verified != "" && b.Key && b.staticTree == live["staticTree"] && matches {
					c.Passed = true
					c.Manual = false
					c.Status = "healthy"
					c.Detail = "Reconstructed locally. The entry page and complete file digest match the live static release."
				} else if !c.Passed {
					c.Detail = "Test a current release archive and compare its restored files with the published website."
				}
			}
		}
	}
	for i := range b.Components {
		c := &b.Components[i]
		if c.Passed {
			continue
		}
		if strings.HasPrefix(c.Detail, "Settings changed") || strings.HasPrefix(c.Detail, "Evidence expired") {
			c.Status = "outdated"
		}
		if b.Failed && (c.Key == "databaseRestore" && b.Scope == "Database" || c.Key == "siteRestore" && b.Scope == "Release files") {
			c.Status = "failed"
			c.Detail = "Latest restore failed. Check Activity, the recovery key and local disk space."
		}
		if c.Key == "databaseRestore" && (!b.Readable || !b.Key || b.Latest == nil) {
			c.Status = "unavailable"
		}
	}
}

// A restore receipt proves only the components that were actually reconstructed.
// Application boot and job execution are separate evidence.
func (b *Recovery) siteFiles(s models.Server, p models.Project, live models.Resource, files []services.LocalBackup, now time.Time) {
	var last services.LocalBackup
	for _, f := range files {
		if f.SiteFiles && services.SnapshotProject(f) == p.ID && !f.Created.After(now) && f.Created.After(last.Created) {
			last = f
		}
	}
	if last.File == "" {
		return
	}
	stamp, err := time.Parse(time.RFC3339, last.Verified)
	valid := err == nil && last.Project == p.ID && !stamp.After(now) && stamp.Unix() >= last.Created.Unix() && now.Sub(stamp) < 90*24*time.Hour
	proof := last.Site
	for i := range b.Components {
		c := &b.Components[i]
		if c.Passed || c.Key == "repository" || c.Key == "databaseRestore" || live["current"] == "" {
			continue
		}
		switch {
		case !last.Key:
			c.Status = "unavailable"
			c.Detail = "The site file recovery key is missing on this Mac."
		case last.Failed:
			c.Status = "failed"
			c.Detail = "The latest site file restore failed. Check Activity and verify archive storage."
		case !valid || proof == nil:
			c.Status = "outdated"
			c.Detail = "Test the latest site files on this Mac."
		case proof.Binding != services.SiteBinding(s, p, live):
			c.Status = "outdated"
			c.Detail = "The active release or site mapping changed. Save a matching file archive."
		default:
			switch c.Key {
			case "environmentRestore":
				c.Passed = proof.Environment
				if c.Passed && proof.Cached {
					c.Status, c.Manual = "healthy", false
					c.Detail = "Restored cached runtime configuration. This isolated release has no environment file."
					continue
				}
			case "secretRestore":
				c.Detail = "Confirm independent recovery of all required application secrets."
				if proof.ConfigurationMatched && proof.Environment && proof.ApplicationKey {
					c.Detail = "Restored configuration matches the source byte for byte, including the application key. Confirm external secrets separately."
				} else if proof.ApplicationKey {
					c.Detail = "Application key restored privately. Confirm any additional external secrets separately."
				}
			case "uploadsRestore":
				c.Passed = proof.Uploads
			case "schedulerRestore":
				c.Passed = proof.Schedule
			case "workerRestore":
				c.Passed = proof.Worker
				if !c.Passed && proof.ConfigurationMatched && proof.Synchronous && live["workerInventory"] == "none" {
					c.Passed, c.Manual, c.Status = true, false, "not_applicable"
					c.Detail = "Synchronous queue configured. No associated Supervisor or systemd worker found."
					continue
				}
			case "siteRestore":
				if proof.Entry {
					c.Detail = "Release files and entry point restored. Verify application startup in isolation before confirming full recovery."
				}
			}
			if c.Passed {
				c.Status = "healthy"
				c.Manual = false
				c.Detail = "Encrypted site archive restored on " + last.Verified + ". No application code or jobs ran."
			}
		}
	}
}

// Missing inventory is never evidence that a worker is unnecessary.
func noManagedWorker(p models.Project, inv map[string][]models.Resource) bool {
	if p.Kind != "Laravel PHP" || p.Root == "" || p.Owner == "" || len(inv["supervisor"]) == 0 || len(inv["systemd"]) == 0 {
		return false
	}
	for key := range p.Links.V {
		if strings.HasPrefix(key, "supervisor:") || strings.HasPrefix(key, "systemd:") {
			return false
		}
	}
	for _, kind := range []string{"supervisor", "systemd"} {
		for _, job := range inv[kind] {
			dir := strings.TrimRight(job["directory"], "/")
			if dir == p.Root || strings.HasPrefix(dir, p.Root+"/") || strings.HasPrefix(job["name"], "harbor-"+p.Owner+"-worker-") || kind == "supervisor" && dir == "" {
				return false
			}
		}
	}
	return true
}
