package actions

import (
	"app/models"
	"crypto/rand"
	"encoding/hex"
	"slices"
)

func AdminTasks() map[string][]string {
	return map[string][]string{"project": {"db-isolate", "db-stage", "db-activate", "db-verify", "db-migrate", "db-recover", "process", "renew-due", "worker", "schedule", "php", "renewal"}, "server": {"monitor", "disk", "clean-cache", "ubuntu-security", "ubuntu-patches", "audit", "mysql-create", "packages", "firewall", "restart", "database"}}
}
func AdminScope(task string) string {
	for scope, names := range AdminTasks() {
		if slices.Contains(names, task) {
			return scope
		}
	}
	return ""
}
func AdminPlan(s models.Server, p models.Project, task string) models.OperationPlan {
	raw := make([]byte, 24)
	rand.Read(raw)
	return models.OperationPlan{ServerID: s.ID, ProjectID: p.ID, Task: task, Ticket: hex.EncodeToString(raw), Digest: models.PlanDigest(s, p, task), State: "ready"}
}
