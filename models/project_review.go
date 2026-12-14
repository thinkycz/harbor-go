package models

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"go.laravel.com/model"
)

type ProjectReview struct {
	ID           int64     `json:"id"`
	ServerID     int64     `json:"serverId"`
	ProjectID    int64     `json:"projectId"`
	Area         string    `json:"area"`
	Scope        string    `json:"scope"`
	State        string    `json:"state"`
	DatabaseName string    `json:"databaseName"`
	Runtime      string    `json:"runtime"`
	Migration    string    `json:"migration"`
	Generation   string    `json:"generation"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"-"`
}

func ReviewScope(s Server, p Project) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintln(s.ID, s.Host, s.Port, s.RemoteUser, p.ID, p.Root, p.Owner, p.Domain, p.Repo, p.Branch, p.Settings.V["current"]))))
}

func LatestReview(ctx context.Context, p Project, area string) (ProjectReview, error) {
	rows, err := model.Query[ProjectReview]().WhereEq("server_id", p.ServerID).WhereEq("project_id", p.ID).WhereEq("area", area).OrderByDesc("id").Limit(1).Get(ctx)
	if err != nil || len(rows) == 0 {
		return ProjectReview{}, err
	}
	return rows[0], nil
}
