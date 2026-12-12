package seeders

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database},
}

func database(ctx context.Context) error {
	switch config.From(ctx).App.Env {
	case config.Staging, config.Production:
		return nil
	}

	exists, err := model.Query[models.User]().Exists(ctx)
	if err != nil || exists {
		return err
	}

	password, err := hash.Make(ctx, "password")
	if err != nil {
		return err
	}

	_, _, err = model.FirstOrCreate[models.User](ctx,
		db.Values{"email": "test@test.com"},
		db.Values{
			"name":              "Test User",
			"password":          password,
			"locale":            models.DefaultLocale,
			"email_verified_at": date.Now(ctx),
		},
	)

	return err
}
