package models

import (
	"time"

	"go.laravel.com/db"
)

type Project struct {
	ID        int64                      `json:"id"`
	ServerID  int64                      `json:"serverId"`
	Name      string                     `json:"name"`
	Root      string                     `json:"root"`
	Owner     string                     `json:"owner"`
	Kind      string                     `json:"kind"`
	Domain    string                     `json:"domain"`
	Repo      string                     `json:"repo"`
	Branch    string                     `json:"branch"`
	Links     db.JSON[map[string]string] `json:"links"`
	Settings  db.JSON[Resource]          `json:"settings"`
	CreatedAt time.Time                  `json:"createdAt"`
	UpdatedAt time.Time                  `json:"updatedAt"`
}

type Deployment struct {
	ID          int64             `json:"id"`
	ProjectID   int64             `json:"projectId"`
	OperationID int64             `json:"operationId"`
	RequestID   string            `json:"requestId"`
	Status      string            `json:"status"`
	Revision    string            `json:"revision"`
	Previous    string            `json:"previous"`
	Candidate   string            `json:"candidate"`
	Settings    db.JSON[Resource] `json:"-"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

type ScriptVersion struct {
	ID        int64     `json:"id"`
	ProjectID int64     `json:"projectId"`
	Build     string    `json:"build"`
	Migrate   string    `json:"migrate"`
	Post      string    `json:"post"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"-"`
}
