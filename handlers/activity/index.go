package activity

import (
	"app/services"
	"go.laravel.com/web"
)

func Index(r *web.Request) *web.Response {
	return web.JSON(services.Tasks(0, 0, false)).WithHeader("Cache-Control", "no-store")
}
