package actions

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"time"

	"app/models"
	"app/services"
)

//go:embed remote/catalogs.py
var catalogReaders string

const requiresSudo = "Requires sudo"

// Only these fixed reads run as administrator. The rest of the scan, including
// discovery of files owned by application users, stays on the ordinary connection.
func readCatalogs(ctx context.Context, s models.Server, data map[string]report) {
	const setup = "\nos.environ.update(PATH='/usr/sbin:/usr/bin:/sbin:/bin', LC_ALL='C')\n"
	program := ""
	if security, ok := data["security"]; ok && security.Issue == "" {
		program += "collect('security', protected_security)\n"
	}
	for _, read := range []struct{ kind, call string }{
		{"rootCron", "collect('rootCron', lambda: crons(root=True, elevated=True))"},
		{"mysql", "collect('mysql', lambda: databases('mysql', elevated=True))"},
		{"postgresql", "collect('postgresql', lambda: databases('postgresql', elevated=True))"},
	} {
		if data[read.kind].Issue == requiresSudo {
			program += read.call + "\n"
		}
	}
	if data["projectCron"].Issue == requiresSudo {
		owners := map[string]bool{}
		for _, p := range data["projects"].Items {
			owner := p["owner"]
			if owner != s.RemoteUser && owner != "root" && regexp.MustCompile("^[a-z_][a-z0-9_-]*$").MatchString(owner) {
				owners[owner] = true
			}
		}
		if len(owners) > 0 {
			program += "accounts=[]\n"
			for owner := range owners {
				program += fmt.Sprintf("accounts.append(%q)\n", owner)
			}
			program += "collect('projectCron', lambda: (j for a in accounts for j in crons(account=a,elevated=True)))\n"
		}
	}
	if program == "" {
		return
	}
	deadline, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, err := services.From(ctx).Administrator.Run(deadline, s, []byte(catalogReaders+setup+program+"print(json.dumps(results))\n"), nil)
	if errors.Is(err, services.ErrLocked) {
		return
	}
	var results map[string]report
	if err != nil || json.Unmarshal(output, &results) != nil {
		results = nil
	}
	mergeCatalogs(data, results)
}

func mergeCatalogs(data, results map[string]report) {
	for _, row := range data["security"].Items {
		if row["state"] != requiresSudo {
			continue
		}
		row["state"], row["review"] = "Unknown", "Administrator check incomplete."
		for _, checked := range results["security"].Items {
			if checked["name"] == row["name"] && checked["state"] != "" {
				row["state"], row["review"] = checked["state"], checked["review"]
				break
			}
		}
	}
	for kind, label := range map[string]string{"projectCron": "Project schedules", "rootCron": "Root crontab", "mysql": "mysql", "postgresql": "postgresql"} {
		if data[kind].Issue != requiresSudo {
			continue
		}
		r, ok := results[kind]
		if !ok || (r.Items == nil && r.Issue == "") {
			r = report{Issue: "Administrator check incomplete. Check sudo access and scan again."}
		}
		data[kind] = r
		for _, row := range data["diagnostics"].Items {
			if row["name"] != label {
				continue
			}
			row["state"], row["detail"], row["remedy"] = "Healthy", "Verified with unlocked sudo", ""
			if r.Issue != "" {
				row["state"], row["detail"], row["remedy"] = "Inaccessible", r.Issue, "Review administrator access and the local service."
			}
		}
	}
}
