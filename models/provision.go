package models

import (
	"time"

	"go.laravel.com/db"
)

type Plan struct {
	Output    string `json:"output,omitempty"`
	SQLite    bool   `json:"sqlite,omitempty"`
	ServerID  int64  `json:"serverId"`
	Name      string `json:"name"`
	Owner     string `json:"owner"`
	Kind      string `json:"kind"`
	Domain    string `json:"domain"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
	Root      string `json:"root"`
	PHP       string `json:"php"`
	Database  bool   `json:"database"`
	Static    bool   `json:"static"`
	Workers   int    `json:"workers"`
	Instances int    `json:"instances"`
	Scheduler bool   `json:"scheduler"`
	TLS       bool   `json:"tls"`
}
type Provision struct {
	ID          int64         `json:"id"`
	ServerID    int64         `json:"serverId"`
	OperationID int64         `json:"operationId"`
	Token       string        `json:"-"`
	Root        string        `json:"root"`
	Spec        db.JSON[Plan] `json:"spec"`
	PublicKey   string        `json:"publicKey"`
	Status      string        `json:"status"`
	CreatedAt   time.Time     `json:"-"`
	UpdatedAt   time.Time     `json:"-"`
}
