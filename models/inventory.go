package models

import (
	"time"

	"go.laravel.com/db"
)

type Step struct {
	Name   string    `json:"name"`
	Status string    `json:"status"`
	Detail string    `json:"detail"`
	At     time.Time `json:"at"`
}
type Operation struct {
	ID         int64           `json:"id"`
	ServerID   int64           `json:"serverId"`
	Kind       string          `json:"kind"`
	Target     string          `json:"target"`
	Status     string          `json:"status"`
	Summary    string          `json:"summary"`
	Steps      db.JSON[[]Step] `json:"steps"`
	StartedAt  *time.Time      `json:"startedAt"`
	FinishedAt *time.Time      `json:"finishedAt"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"-"`
}
type Resource map[string]string
type MissingResource struct {
	Resolution string    `json:"resolution,omitempty"`
	NativeID   string    `json:"nativeId"`
	LastSeen   time.Time `json:"lastSeen"`
}
type Observation struct {
	IssueHistory db.JSON[[]Resource]        `json:"issueHistory"`
	Missing      db.JSON[[]MissingResource] `json:"missing"`
	ID           int64                      `json:"id"`
	ServerID     int64                      `json:"serverId"`
	Kind         string                     `json:"kind"`
	CheckedAt    *time.Time                 `json:"checkedAt"`
	Items        db.JSON[[]Resource]        `json:"items"`
	Issue        string                     `json:"issue"`
	CreatedAt    time.Time                  `json:"-"`
	UpdatedAt    time.Time                  `json:"attemptedAt"`
}
