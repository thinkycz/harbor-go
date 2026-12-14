package settings

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
)

func Show(r *web.Request) *web.Response { return inertia.Render("Settings", inertia.Props{}) }
func Store(r *web.Request) *web.Response {
	input, err := r.Bind[models.Preference]()
	if err != nil {
		return web.Abort(422)
	}
	if !input.Valid() {
		return web.Invalid("folder", "Check SSH user, key path, port, PHP version and folder name.")
	}
	err = models.SaveDefaults(r, input, false)
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/settings")
}
