package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"os"
	"path/filepath"
	"time"
)

type OperationPlan struct {
	ID, ServerID, ProjectID     int64
	Task, Ticket, Digest, State string
	CreatedAt, UpdatedAt        time.Time
}

func PlanDigest(s Server, p Project, input any) string {
	return ConnectionDigest(s, p, []any{input, sshTrust()})
}

// Expire outstanding approvals when OpenSSH trust or alias configuration changes.
// Long-lived provisioning history keeps the stable connection digest separately.
func sshTrust() string {
	home, _ := os.UserHomeDir()
	files := []string{filepath.Join(home, ".ssh", "known_hosts"), filepath.Join(home, ".ssh", "known_hosts2"), filepath.Join(home, ".ssh", "config"), "/etc/ssh/ssh_known_hosts", "/etc/ssh/ssh_config"}
	if config := os.Getenv("HARBOR_SSH_CONFIG"); config != "" {
		files = append(files, config)
	}
	if os.Getenv("HARBOR_MODE") == "lab" {
		files = []string{filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "known_hosts")}
	}
	h := sha256.New()
	for _, file := range files {
		fmt.Fprintf(h, "%q:", file)
		if info, e := os.Stat(file); e == nil && info.Mode().IsRegular() {
			if data, e := os.ReadFile(file); e == nil {
				fmt.Fprintf(h, "%x", sha256.Sum256(data))
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func ConnectionDigest(s Server, p Project, input any) string {
	// Hash the underlying maps in sorted key order, independent of the DB JSON codec.
	links, settings := p.Links.V, p.Settings.V
	p.Links.V = nil
	p.Settings.V = nil
	data, err := json.Marshal([]any{s.ID, s.Name, s.Host, s.Port, s.RemoteUser, s.Username, s.KeyPath, p, links, settings, input})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (plan OperationPlan) Valid(ctx context.Context, digest string) bool {
	age := date.Now(ctx).Sub(plan.CreatedAt)
	return plan.State == "ready" && digest != "" && digest == plan.Digest && age >= 0 && age < 10*time.Minute
}

func ConsumeAdminPlan(ctx context.Context, ticket string) (OperationPlan, error) {
	var zero OperationPlan
	invalid := errors.New("invalid, expired or changed administrator plan")
	if ticket == "" {
		return zero, invalid
	}
	plan, err := model.Query[OperationPlan]().WhereEq("ticket", ticket).WhereEq("state", "ready").First(ctx)
	if err != nil || plan.Task == "deploy" {
		return zero, invalid
	}
	s, err := model.Find[Server](ctx, plan.ServerID)
	if err != nil {
		return zero, err
	}
	var p Project
	if plan.ProjectID != 0 {
		p, err = model.Query[Project]().WhereEq("server_id", s.ID).Find(ctx, plan.ProjectID)
		if err != nil {
			return zero, err
		}
	}
	if !plan.Valid(ctx, PlanDigest(s, p, plan.Task)) {
		return zero, invalid
	}
	n, err := model.Query[OperationPlan]().WhereEq("id", plan.ID).WhereEq("state", "ready").Update(ctx, db.Values{"state": "used"})
	if err != nil || n != 1 {
		return zero, invalid
	}
	return plan, nil
}
