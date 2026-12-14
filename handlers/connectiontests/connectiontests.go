package connectiontests

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/serverinput"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[serverinput.Form]()
	if err != nil {
		return web.Fail(err)
	}
	identity, err := services.From(r).Probe(r, form.Connection())
	if services.NeedsReview(err) {
		identity, err = services.ReviewHost(r, form.Connection())
	}
	if err != nil {
		return web.Invalid("host", err.Error())
	}
	message := "Connected as " + identity.User + " · " + identity.OS
	if !identity.Sudo {
		message += " · Limited sudo permissions"
	}
	inertia.Flash(r, "connection", message)
	return web.Back()
}
