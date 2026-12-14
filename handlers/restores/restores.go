package restores

import (
	"app/handlers/activity"
	"app/models"
	"app/services"
	"context"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		File   string `json:"file"`
		Engine string `json:"engine"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	return activity.Run(r, s.ID, "Restore an isolated copy · "+s.Name, func(ctx context.Context) (any, error) {
		path, e := services.RestoreCopy(ctx, s.ID, s.Name, form.File, form.Engine)
		if e != nil {
			return map[string]string{"message": e.Error()}, e
		}
		return map[string]string{"path": path}, nil
	})
}
