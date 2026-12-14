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
	"time"
)

type OperationPlan struct {
	ID, ServerID, ProjectID     int64
	Task, Ticket, Digest, State string
	CreatedAt, UpdatedAt        time.Time
}

func PlanDigest(s Server, p Project, input any) string {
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
