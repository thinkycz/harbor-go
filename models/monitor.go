package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go.laravel.com/model"
	"regexp"
	"strings"
	"time"
)

type MonitorDraft struct {
	ID            int64     `json:"id"`
	ServerID      int64     `json:"serverId"`
	Configuration string    `json:"configuration"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"-"`
}

type HandoverCheck struct {
	ID        int64     `json:"id"`
	ServerID  int64     `json:"serverId"`
	ProjectID int64     `json:"projectId"`
	Scope     string    `json:"scope"`
	Criterion string    `json:"criterion"`
	Reference string    `json:"reference"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"-"`
}

func RepositoryScope(s Server, p Project) string {
	data, _ := json.Marshal([]any{s.ID, s.Host, s.Port, s.RemoteUser, s.KeyPath, p.ID, p.Root, p.Owner, p.Repo, p.Branch, p.Settings.V["deployKey"], p.Settings.V["interactive"], p.Settings.V["checkout"]})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// Only an actual remote branch lookup can issue this receipt.
func RecordPublished(ctx context.Context, s Server, p Project, revision string) error {
	revision = strings.TrimSpace(revision)
	if p.ID == 0 || p.ServerID != s.ID || p.Repo == "" || p.Branch == "" || !regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$").MatchString(revision) {
		return nil
	}
	return model.Create(ctx, &HandoverCheck{ServerID: s.ID, ProjectID: p.ID, Criterion: "published", Scope: RepositoryScope(s, p), Reference: revision})
}
