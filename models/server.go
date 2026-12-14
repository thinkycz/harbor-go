package models

import "time"

type Server struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Username    string    `json:"username"`
	Environment string    `json:"environment"`
	KeyPath     string    `json:"-"`
	OS          string    `json:"os"`
	RemoteUser  string    `json:"remoteUser"`
	CheckedAt   time.Time `json:"checkedAt"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`
}
