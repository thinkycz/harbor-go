package models

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Preference struct {
	IncidentNotifications bool      `json:"incidentNotifications"`
	ID                    int64     `json:"-"`
	Username              string    `json:"username"`
	Port                  string    `json:"port"`
	KeyPath               string    `json:"keyPath"`
	Folder                string    `json:"folder"`
	PHP                   string    `json:"php"`
	CreatedAt             time.Time `json:"-"`
	UpdatedAt             time.Time `json:"-"`
}

func Defaults(ctx context.Context) (Preference, error) {
	p, err := model.Query[Preference]().First(ctx)
	if db.IsNotFound(err) {
		return Preference{Folder: "html", PHP: "8.4"}, nil
	}
	return p, err
}

func (input Preference) Valid() bool {
	port, err := strconv.Atoi(input.Port)
	if input.Port != "" && (err != nil || port < 1 || port > 65535) || !regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_.-]{0,63})?$`).MatchString(input.Username) || !regexp.MustCompile(`^8\.[0-9]$`).MatchString(input.PHP) || !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,60}$`).MatchString(input.Folder) {
		return false
	}
	if input.KeyPath != "" && (!(strings.HasPrefix(input.KeyPath, "/") || strings.HasPrefix(input.KeyPath, "~/")) || strings.ContainsAny(input.KeyPath, "\r\n%$") || len(input.KeyPath) > 1024) {
		return false
	}
	return true
}

func SaveDefaults(ctx context.Context, input Preference, preserveKey bool) error {
	previous, err := Defaults(ctx)
	if err != nil {
		return err
	}
	if preserveKey {
		input.KeyPath = previous.KeyPath
	}
	input.ID, input.CreatedAt = previous.ID, previous.CreatedAt
	if input.ID == 0 {
		return model.Create(ctx, &input)
	}
	return model.Save(ctx, &input)
}
