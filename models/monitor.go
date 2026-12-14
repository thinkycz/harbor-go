package models

import "time"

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
