package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Preference struct {
	ID        int64     `json:"-"`
	Username  string    `json:"username"`
	Port      string    `json:"port"`
	KeyPath   string    `json:"keyPath"`
	Folder    string    `json:"folder"`
	PHP       string    `json:"php"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func Defaults(ctx context.Context) (Preference, error) {
	p, err := model.Query[Preference]().First(ctx)
	if db.IsNotFound(err) {
		return Preference{Folder: "html", PHP: "8.4"}, nil
	}
	return p, err
}
