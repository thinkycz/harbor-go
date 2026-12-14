package readiness

import (
	"app/models"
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
		detail = "Restore verified " + b.Verified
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
}
