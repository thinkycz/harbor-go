package rollbacks

import (
	"go.laravel.com/web"

	"app/handlers/deployments"
)

func Store(r *web.Request) *web.Response { return deployments.Start(r, true) }
