package handovers

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/handlers/readiness"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	server, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	observations, err := model.Query[models.Observation]().WhereEq("server_id", server.ID).OrderBy("kind").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", server.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Harbor inventory and recovery · %s · %s\n\n", label(server.Name), date.Now(r).UTC().Format(time.RFC3339))
	health, err := readiness.Build(r, server)
	if err != nil {
		return web.Fail(err)
	}
	if h := health.History; h != nil {
		fmt.Fprintf(&report, "Server history · Forge retired and subscription cancelled · Owner confirmation recorded %s\n", h.RecordedAt.UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(&report, "Operational health · %s · %s\n", health.Status, health.NextAction)
	for _, b := range health.Recovery {
		fmt.Fprintf(&report, "%s · %s · last restore verification %s · key available %t\n", label(b.Domain), b.Scope, label(b.Verified), b.Key)
		for _, c := range b.Components {
			fmt.Fprintf(&report, "  %s · %s\n", label(c.Label), label(c.Status))
		}
	}
	report.WriteString("Confirm environment, shared uploads and revision separately. A database export alone cannot rebuild a website.\n")
	report.WriteString("PRIVATE WORKING COPY · Keep credentials outside this report.\n[ ] Verify SSH, console access, release rollback and local backup restoration.\n[ ] Review sites, DNS, schedules, monitoring and external triggers.\n")
	if len(observations) == 0 {
		report.WriteString("Inventory unavailable. Run a server scan.\n")
	}
	for _, obs := range observations {
		stamp := "Never"
		if obs.CheckedAt != nil {
			stamp = obs.CheckedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&report, "\n%s · last checked %s · %d observed\n", obs.Kind, stamp, len(obs.Items.V))
		if obs.Issue != "" {
			fmt.Fprintf(&report, "REVIEW · %s · results may be stale\n", label(obs.Issue))
		}
		for _, missing := range obs.Missing.V {
			fmt.Fprintf(&report, "[ ] MISSING · %s · last seen %s · verify disposition ____________________\n", label(missing.NativeID), missing.LastSeen.UTC().Format(time.RFC3339))
		}
		if obs.Kind == "health" || obs.Kind == "runtimes" {
			continue
		}
		for _, item := range obs.Items.V {
			fmt.Fprintf(&report, "[ ] %s", label(item["name"]))
			if obs.Kind == "monitoring" && item["name"] == "Monitor" {
				fmt.Fprintf(&report, " · %s healthy hours at last sample · mode %s · confirm coverage and investigate gaps", label(item["healthyHours"]), label(item["mode"]))
			}
			for _, field := range []string{"owner", "root", "domains", "schedule", "renewal", "state", "status", "lastSuccess", "expires", "localTLS", "lastRenewal", "renewalFailure", "verified", "restored", "detail", "review", "revision"} {
				if item[field] != "" {
					fmt.Fprintf(&report, " · %s", label(item[field]))
				}
			}
			report.WriteString(" · disposition and evidence ____________________\n")
		}
	}
	for _, p := range projects {
		fmt.Fprintf(&report, "\n%s · %s · %s · %s\n", label(p.Name), label(p.Domain), label(p.Root), label(p.Owner))
		fmt.Fprintf(&report, "Workflow %s · triggers %s · branch %s · recorded target %s · adoption revision %s\n", label(p.Settings.V["workflow"]), label(p.Settings.V["trigger"]), label(p.Branch), label(p.Settings.V["current"]), label(p.Settings.V["adoptedRevision"]))
		links := make([]string, 0, len(p.Links.V))
		for key, scope := range p.Links.V {
			links = append(links, label(scope)+" · "+label(key))
		}
		slices.Sort(links)
		for _, link := range links {
			fmt.Fprintf(&report, "  %s\n", link)
		}
		last, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			fmt.Fprintf(&report, "Last recorded attempt #%d · %s · %s · previous %s\n", last.OperationID, label(last.Status), label(last.Revision), label(last.Previous))
		}
		report.WriteString("[ ] Review linked resources, shared files, Git access and migration compatibility.\n[ ] Record approved window and rollback procedure. Pause competing deploy triggers.\n[ ] Verify manual deployment, revision, HTTPS, storage, database and logs.\n[ ] Check worker and scheduler ownership and automatic certificate renewal.\nRecovery contact and instructions ____________________\nExceptions and dated evidence ____________________\n")
	}
	report.WriteString("\nRecovery guide\nKeep independent provider console and SSH access. If an attempt is unknown, reconnect, inspect the recorded operation and compare current with the last known healthy target. Never replay a migration on an unknown result.\nOn failed activation, verify restored nginx, worker ownership and the previous target. Use the reviewed rollback only with a compatible database. Restore backups into isolation before considering any production restore. Resume external triggers only when Harbor is idle and the original workflow is safe.\n[ ] Verify local monitoring, certificate renewal and public TLS. No external outage notification.\n[ ] Verify a staging renewal for each managed certificate, its timer, reload hook and live names.\n")
	report.WriteString("\nLast recovery test and operator ____________________\n")
	digest := sha256.Sum256([]byte(report.String()))
	fmt.Fprintf(&report, "SHA-256 of preceding UTF-8 bytes · %x\n", digest)
	return web.Text(report.String()).WithHeader("Cache-Control", "no-store").WithHeader("Content-Disposition", "attachment; filename=harbor-handover.txt")
}

func label(s string) string { return strings.Join(strings.Fields(s), " ") }
