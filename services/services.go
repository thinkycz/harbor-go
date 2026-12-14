package services

import (
	"app/models"
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	BeforeDeployment func(context.Context, models.Server, models.Project) error
	Administrator    *AdminSession
	Remote           Remote
	Probe            func(context.Context, Connection) (Identity, error)
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{BeforeDeployment: BeforeDeployment, Administrator: &AdminSession{}, Probe: ProbeSSH, Remote: runPython}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
